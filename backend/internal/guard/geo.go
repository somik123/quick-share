package guard

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/somik123/quick-share/backend/internal/config"
)

// Geo is the optional country filter. It asks the ip2country service (GEO_API_URL) and lets an IP in
// when ANY of its data sources puts it in ALLOWED_COUNTRIES, so sources that disagree never lock
// out a real visitor. It fails open: while ip2country is down or doesn't know an IP, everyone is let
// in. Same behaviour as temp-mail's geofence.
type Geo struct {
	enabled bool
	url     string
	allowed []string
	client  *http.Client
	log     *slog.Logger
	now     func() time.Time

	mu        sync.Mutex
	cache     map[netip.Addr]geoEntry
	downUntil time.Time
}

type geoEntry struct {
	allowed bool
	until   time.Time
}

const (
	geoCacheFor = 6 * time.Hour
	geoMaxCache = 20000
	geoDownFor  = time.Minute
)

func NewGeo(cfg *config.Config, log *slog.Logger, now func() time.Time) *Geo {
	g := &Geo{
		client: &http.Client{Timeout: 3 * time.Second},
		log:    log,
		now:    now,
		cache:  map[netip.Addr]geoEntry{},
	}
	g.Configure(cfg)
	return g
}

// Configure applies GEO_API_URL and ALLOWED_COUNTRIES (compose settings, so in practice at start;
// Apply calls it again on every settings save, which changes nothing here).
func (g *Geo) Configure(cfg *config.Config) {
	enabled := cfg.GeoAPIURL != "" && len(cfg.AllowedCountries) > 0
	g.mu.Lock()
	changed := enabled != g.enabled || cfg.GeoAPIURL != g.url || !slices.Equal(cfg.AllowedCountries, g.allowed)
	g.enabled, g.url, g.allowed = enabled, cfg.GeoAPIURL, slices.Clone(cfg.AllowedCountries)
	if changed {
		clear(g.cache)
		g.downUntil = time.Time{}
	}
	g.mu.Unlock()
	if changed && enabled {
		g.log.Info("country filter on", "allowed", strings.Join(cfg.AllowedCountries, ","))
	} else if changed {
		g.log.Info("country filter off")
	}
}

// Enabled tells whether the filter is on.
func (g *Geo) Enabled() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.enabled
}

// Allowed is false only when ip is known to be outside the allowed countries. Private and loopback
// addresses are always allowed.
func (g *Geo) Allowed(ip netip.Addr) bool {
	g.mu.Lock()
	enabled, url, allowedList := g.enabled, g.url, g.allowed
	g.mu.Unlock()
	if !enabled || !ip.IsValid() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return true
	}
	now := g.now()
	g.mu.Lock()
	if e, ok := g.cache[ip]; ok && now.Before(e.until) {
		g.mu.Unlock()
		return e.allowed
	}
	if now.Before(g.downUntil) {
		g.mu.Unlock()
		return true
	}
	g.mu.Unlock()

	countries, err := g.lookup(url, ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		if !now.Before(g.downUntil) {
			g.log.Warn("country filter: ip2country didn't answer; letting everyone in for a minute", "err", err)
		}
		g.downUntil = now.Add(geoDownFor)
		return true
	}
	allowed := len(countries) == 0 // unknown IPs are let in
	for _, c := range countries {
		if slices.Contains(allowedList, c) {
			allowed = true
		}
	}
	if len(g.cache) >= geoMaxCache {
		clear(g.cache)
	}
	g.cache[ip] = geoEntry{allowed: allowed, until: now.Add(geoCacheFor)}
	if !allowed {
		g.log.Info("country filter refused", "ip", ip.String(), "countries", strings.Join(countries, ","))
	}
	return allowed
}

func (g *Geo) lookup(url string, ip netip.Addr) ([]string, error) {
	resp, err := g.client.Get(url + "/" + ip.String())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var data struct {
		Country    any   `json:"country"`
		RawCountry []any `json:"raw_country"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&data); err != nil {
		return nil, err
	}
	raw := data.RawCountry
	if raw == nil {
		raw = []any{data.Country}
	}
	var out []string
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			continue
		}
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" && s != "UNKNOWN" && s != "LOCAL" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// Prune drops expired cache entries.
func (g *Geo) Prune() {
	now := g.now()
	g.mu.Lock()
	for ip, e := range g.cache {
		if !now.Before(e.until) {
			delete(g.cache, ip)
		}
	}
	g.mu.Unlock()
}
