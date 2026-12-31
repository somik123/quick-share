package guard

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/somik123/quick-share/backend/internal/config"
	"github.com/somik123/quick-share/backend/internal/db"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		remote, xff, want string
	}{
		{"203.0.113.5:1234", "", "203.0.113.5"},
		{"203.0.113.5:1234", "1.2.3.4", "203.0.113.5"},              // untrusted peer: header ignored
		{"10.0.0.2:1234", "198.51.100.7", "198.51.100.7"},           // via proxy
		{"10.0.0.2:1234", "1.2.3.4, 198.51.100.7", "198.51.100.7"},  // client-sent prefix ignored
		{"10.0.0.2:1234", "198.51.100.7, 10.0.0.9", "198.51.100.7"}, // two proxies
		{"10.0.0.2:1234", "garbage", "10.0.0.2"},
		{"[::ffff:203.0.113.5]:1", "", "203.0.113.5"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r, trusted).String(); got != c.want {
			t.Errorf("%s / %q: got %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(config.Rate{N: 3, Per: time.Minute}, func() time.Time { return now })
	for i := 0; i < 3; i++ {
		if !l.Allow("a", 1) {
			t.Fatal("refused too early")
		}
	}
	if l.Allow("a", 1) {
		t.Fatal("4th allowed")
	}
	if !l.Allow("b", 1) {
		t.Fatal("keys aren't separate")
	}
	if l.RetryAfter("a") <= 0 {
		t.Fatal("retry-after should be positive")
	}
	now = now.Add(20 * time.Second) // one unit refills every 20 s
	if !l.Allow("a", 1) || l.Allow("a", 1) {
		t.Fatal("refill wrong")
	}
}

func newGuard(t *testing.T, env map[string]string, now *time.Time) *Guard {
	t.Helper()
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	g, err := New(config.NewLive(cfg), d, slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestAutoBlockDoublesThenPermanent(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	g := newGuard(t, map[string]string{"AUTO_BLOCK_STRIKES": "2", "BLOCK_MINUTES": "10", "AUTO_BLOCK_PERMANENT_AFTER": "3"}, &now)
	ip := netip.MustParseAddr("198.51.100.7")

	g.Strike(ip, "test")
	if g.Blocked(ip) {
		t.Fatal("blocked after one strike")
	}
	g.Strike(ip, "test")
	if !g.Blocked(ip) {
		t.Fatal("not blocked after two strikes")
	}
	now = now.Add(11 * time.Minute) // first block: 10 min
	g.Reload()
	if g.Blocked(ip) {
		t.Fatal("first block should have ended")
	}
	g.Strike(ip, "test")
	g.Strike(ip, "test")
	now = now.Add(11 * time.Minute) // second block: 20 min
	if !g.Blocked(ip) {
		t.Fatal("second block should last 20 minutes")
	}
	now = now.Add(10 * time.Minute)
	g.Reload()
	g.Strike(ip, "test")
	g.Strike(ip, "test")
	now = now.Add(1000 * time.Hour) // third block: permanent
	if !g.Blocked(ip) {
		t.Fatal("third block should be permanent")
	}
}

func TestAllowlistAndManualBlock(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	g := newGuard(t, nil, &now)
	if err := g.AllowlistAdd("192.0.2.0/24", "office"); err != nil {
		t.Fatal(err)
	}
	if err := g.Block("192.0.2.0/24", "x", 0); err != nil {
		t.Fatal(err)
	}
	if g.Blocked(netip.MustParseAddr("192.0.2.9")) {
		t.Fatal("allowlisted IP blocked")
	}
	if err := g.Block("203.0.113.0/24", "x", 5); err != nil {
		t.Fatal(err)
	}
	if !g.Blocked(netip.MustParseAddr("203.0.113.200")) {
		t.Fatal("range block missed")
	}
	if err := g.AllowlistAdd("203.0.113.200", "friend"); err != nil {
		t.Fatal(err)
	}
	if g.Blocked(netip.MustParseAddr("203.0.113.200")) {
		t.Fatal("admin allowlist ignored")
	}
	if err := g.Block("nonsense", "x", 0); err == nil {
		t.Fatal("bad CIDR accepted")
	}
}

func TestGeo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/198.51.100.1":
			io.WriteString(w, `{"country":"DE","raw_country":["DE","SG","DE"]}`)
		case "/198.51.100.2":
			io.WriteString(w, `{"country":"DE","raw_country":["DE","DE"]}`)
		case "/198.51.100.3":
			io.WriteString(w, `{"country":"unknown","raw_country":["UNKNOWN"]}`)
		default:
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	now := time.Unix(1_700_000_000, 0)
	g := newGuard(t, map[string]string{"GEO_API_URL": srv.URL, "ALLOWED_COUNTRIES": "SG,MY"}, &now)
	check := func(ip string, want bool) {
		t.Helper()
		if got := g.Geo.Allowed(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: got %v want %v", ip, got, want)
		}
	}
	check("198.51.100.1", true)  // one source says SG
	check("198.51.100.2", false) // all DE
	check("198.51.100.3", true)  // unknown: let in
	check("10.1.2.3", true)      // private: never checked
	check("198.51.100.9", true)  // ip2country error: fail open
}

func TestSetRateKeepsSpentAllowance(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := NewLimiter(config.Rate{N: 5, Per: time.Hour}, func() time.Time { return now })
	for i := 0; i < 4; i++ {
		l.Allow("k", 1)
	}
	l.SetRate(config.Rate{N: 2, Per: time.Hour}) // 1 left before; capped at the new maximum
	if !l.Allow("k", 1) || l.Allow("k", 1) {
		t.Fatal("spent allowance not kept")
	}
	l.SetRate(config.Rate{N: 100, Per: time.Hour})
	if l.Allow("k", 1) {
		t.Fatal("raising the limit refilled the bucket")
	}
	if !l.Allow("other", 100) {
		t.Fatal("new key doesn't get the new maximum")
	}
}
