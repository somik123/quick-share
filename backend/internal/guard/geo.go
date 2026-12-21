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
		enabled: cfg.GeoAPIURL != "" && len(cfg.AllowedCountries) > 0,
		url:     cfg.GeoAPIURL,
		allowed: cfg.AllowedCountries,
		client:  &http.Client{Timeout: 3 * time.Second},
		log:     log,
		now:     now,
		cache:   map[netip.Addr]geoEntry{},
	}
	if g.enabled {
		log.Info("country filter on", "allowed", strings.Join(cfg.AllowedCountries, ","))
	}
	return g
}

// Enabled tells whether the filter is on.
func (g *Geo) Enabled() bool { return g.enabled }

// Allowed is false only when ip is known to be outside the allowed countries. Private and loopback
// addresses are always allowed.
func (g *Geo) Allowed(ip netip.Addr) bool {
	if !g.enabled || !ip.IsValid() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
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

	countries, err := g.lookup(ip)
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
		if slices.Contains(g.allowed, c) {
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

func (g *Geo) lookup(ip netip.Addr) ([]string, error) {
	resp, err := g.client.Get(g.url + "/" + ip.String())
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
