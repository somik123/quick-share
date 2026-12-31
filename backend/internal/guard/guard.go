package guard

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"sync"
	"time"

	"github.com/somik123/quick-share/backend/internal/config"
)

// Guard bundles the rate limiters, the block list and the allowlist.
type Guard struct {
	cfg *config.Live
	db  *sql.DB
	log *slog.Logger
	now func() time.Time

	API        *Limiter // every API call, per IP
	OpenIP     *Limiter // wrong topic passwords, per IP
	OpenTopic  *Limiter // wrong passwords, per topic
	Create     *Limiter // new topics, per IP
	Post       *Limiter // new messages, per IP
	UploadMB   *Limiter // upload volume in MB, per IP
	AdminLogin *Limiter // admin login attempts, per IP

	Geo *Geo

	mu     sync.RWMutex
	blocks []activeBlock
	allow  []netip.Prefix // the admin's allowlist (database)
	hits   map[int64]int64

	strikeMu    sync.Mutex
	strikes     map[netip.Addr][]time.Time
	lastLogged  map[string]time.Time
	topicPaused map[string]time.Time
}

type activeBlock struct {
	id      int64
	prefix  netip.Prefix
	expires time.Time // zero = permanent
}

// New builds the guard and loads the block list and allowlist from the database.
func New(live *config.Live, db *sql.DB, log *slog.Logger, now func() time.Time) (*Guard, error) {
	cfg := live.Get()
	g := &Guard{
		cfg: live, db: db, log: log, now: now,
		API:         NewLimiter(cfg.RateAPI, now),
		OpenIP:      NewLimiter(cfg.RateOpenPerIP, now),
		OpenTopic:   NewLimiter(cfg.RateOpenPerTopic, now),
		Create:      NewLimiter(cfg.RateCreateTopic, now),
		Post:        NewLimiter(cfg.RatePost, now),
		UploadMB:    NewLimiter(cfg.RateUploadMB, now),
		AdminLogin:  NewLimiter(cfg.RateAdminLogin, now),
		Geo:         NewGeo(cfg, log, now),
		hits:        map[int64]int64{},
		strikes:     map[netip.Addr][]time.Time{},
		lastLogged:  map[string]time.Time{},
		topicPaused: map[string]time.Time{},
	}
	return g, g.Reload()
}

// Apply switches the limiters and the country filter to new settings (from the Settings page).
// Spent allowances are kept; blocks and strikes stay as they are.
func (g *Guard) Apply(cfg *config.Config) {
	g.API.SetRate(cfg.RateAPI)
	g.OpenIP.SetRate(cfg.RateOpenPerIP)
	g.OpenTopic.SetRate(cfg.RateOpenPerTopic)
	g.Create.SetRate(cfg.RateCreateTopic)
	g.Post.SetRate(cfg.RatePost)
	g.UploadMB.SetRate(cfg.RateUploadMB)
	g.AdminLogin.SetRate(cfg.RateAdminLogin)
	g.Geo.Configure(cfg)
}

// Reload reads the active blocks and the allowlist from the database.
func (g *Guard) Reload() error {
	now := g.now().Unix()
	rows, err := g.db.Query(`SELECT id, cidr, expires_at FROM blocks WHERE expires_at IS NULL OR expires_at > ?`, now)
	if err != nil {
		return err
	}
	var blocks []activeBlock
	for rows.Next() {
		var b activeBlock
		var cidr string
		var exp sql.NullInt64
		if err := rows.Scan(&b.id, &cidr, &exp); err != nil {
			rows.Close()
			return err
		}
		if b.prefix, err = config.ParsePrefix(cidr); err != nil {
			continue
		}
		if exp.Valid {
			b.expires = time.Unix(exp.Int64, 0)
		}
		blocks = append(blocks, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = g.db.Query(`SELECT cidr FROM allowlist`)
	if err != nil {
		return err
	}
	var allow []netip.Prefix
	for rows.Next() {
		var cidr string
		if err := rows.Scan(&cidr); err != nil {
			rows.Close()
			return err
		}
		if p, err := config.ParsePrefix(cidr); err == nil {
			allow = append(allow, p)
		}
	}
	rows.Close()

	g.mu.Lock()
	g.blocks, g.allow = blocks, allow
	g.mu.Unlock()
	return rows.Err()
}

// Exempt: IPs on the admin's allowlist are never limited or blocked.
func (g *Guard) Exempt(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return inAny(ip, g.allow)
}

// Blocked reports whether ip is on the block list (and counts the hit).
func (g *Guard) Blocked(ip netip.Addr) bool {
	if !ip.IsValid() || g.Exempt(ip) {
		return false
	}
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, b := range g.blocks {
		if b.prefix.Contains(ip) && (b.expires.IsZero() || now.Before(b.expires)) {
			g.hits[b.id]++
			return true
		}
	}
	return false
}

// Allow spends cost from limiter l for ip. When it's refused, the refusal counts as a strike
// (enough strikes → automatic block). Exempt IPs are always allowed.
func (g *Guard) Allow(l *Limiter, ip netip.Addr, what string, cost float64) bool {
	if g.Exempt(ip) {
		return true
	}
	if l.Allow(ip.String(), cost) {
		return true
	}
	g.Strike(ip, what)
	return false
}

// Strike records a rate-limit hit for ip and blocks it automatically when it keeps happening.
func (g *Guard) Strike(ip netip.Addr, what string) {
	if !ip.IsValid() || g.Exempt(ip) {
		return
	}
	now := g.now()
	g.strikeMu.Lock()
	list := g.strikes[ip]
	kept := list[:0]
	for _, t := range list {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	kept = append(kept, now)
	g.strikes[ip] = kept
	count := len(kept)
	logKey := ip.String() + "|" + what
	shouldLog := now.Sub(g.lastLogged[logKey]) >= time.Minute
	if shouldLog {
		g.lastLogged[logKey] = now
	}
	if g.cfg.Get().AutoBlock && count >= g.cfg.Get().AutoBlockStrikes {
		delete(g.strikes, ip)
	}
	g.strikeMu.Unlock()

	if shouldLog {
		g.Activity("rate_limit", ip.String(), what)
		g.log.Info("rate limit", "ip", ip.String(), "what", what)
	}
	if g.cfg.Get().AutoBlock && count >= g.cfg.Get().AutoBlockStrikes {
		prefix := netip.PrefixFrom(ip, ip.BitLen())
		if _, err := g.AutoBlock(prefix, fmt.Sprintf("%d rate-limit hits in an hour (last: %s)", count, what)); err != nil {
			g.log.Error("auto block failed", "ip", ip.String(), "err", err)
		}
	}
}

// AutoBlock blocks prefix for BLOCK_MINUTES, doubling each time the same address is blocked
// again, and permanently from the AUTO_BLOCK_PERMANENT_AFTER-th time.
func (g *Guard) AutoBlock(prefix netip.Prefix, reason string) (time.Time, error) {
	now := g.now()
	count := 1
	var prev int
	err := g.db.QueryRow(`SELECT block_count FROM blocks WHERE cidr = ? AND auto = 1`, prefix.String()).Scan(&prev)
	if err == nil {
		count = prev + 1
	} else if !errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, err
	}
	var expires sql.NullInt64
	var until time.Time
	if count < g.cfg.Get().AutoBlockPermanentAfter {
		minutes := float64(g.cfg.Get().BlockMinutes) * math.Pow(2, float64(count-1))
		until = now.Add(time.Duration(minutes) * time.Minute)
		expires = sql.NullInt64{Int64: until.Unix(), Valid: true}
	}
	_, err = g.db.Exec(`INSERT INTO blocks (cidr, reason, auto, created_at, expires_at, block_count)
		VALUES (?, ?, 1, ?, ?, ?)
		ON CONFLICT(cidr) DO UPDATE SET reason = excluded.reason, auto = 1, created_at = excluded.created_at,
			expires_at = excluded.expires_at, block_count = excluded.block_count`,
		prefix.String(), reason, now.Unix(), expires, count)
	if err != nil {
		return time.Time{}, err
	}
	how := "permanently"
	if !until.IsZero() {
		how = "until " + until.In(g.cfg.Get().TimeZone).Format("2006-01-02 15:04")
	}
	g.Activity("block", prefix.Addr().String(), fmt.Sprintf("blocked %s (%s; block #%d)", how, reason, count))
	g.log.Warn("ip blocked", "ip", prefix.String(), "until", how, "count", count, "reason", reason)
	return until, g.Reload()
}

// Block is the admin's manual block. minutes 0 = permanent.
func (g *Guard) Block(cidr, reason string, minutes int) error {
	p, err := config.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("not an IP or CIDR: %q", cidr)
	}
	var expires sql.NullInt64
	if minutes > 0 {
		expires = sql.NullInt64{Int64: g.now().Add(time.Duration(minutes) * time.Minute).Unix(), Valid: true}
	}
	_, err = g.db.Exec(`INSERT INTO blocks (cidr, reason, auto, created_at, expires_at) VALUES (?, ?, 0, ?, ?)
		ON CONFLICT(cidr) DO UPDATE SET reason = excluded.reason, auto = 0, created_at = excluded.created_at,
			expires_at = excluded.expires_at`, p.String(), reason, g.now().Unix(), expires)
	if err != nil {
		return err
	}
	return g.Reload()
}

// Unblock removes a block by id.
func (g *Guard) Unblock(id int64) error {
	if _, err := g.db.Exec(`DELETE FROM blocks WHERE id = ?`, id); err != nil {
		return err
	}
	return g.Reload()
}

// AllowlistAdd and AllowlistRemove manage the admin's allowlist.
func (g *Guard) AllowlistAdd(cidr, note string) error {
	p, err := config.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("not an IP or CIDR: %q", cidr)
	}
	if _, err := g.db.Exec(`INSERT INTO allowlist (cidr, note, created_at) VALUES (?, ?, ?)
		ON CONFLICT(cidr) DO UPDATE SET note = excluded.note`, p.String(), note, g.now().Unix()); err != nil {
		return err
	}
	return g.Reload()
}

func (g *Guard) AllowlistRemove(id int64) error {
	if _, err := g.db.Exec(`DELETE FROM allowlist WHERE id = ?`, id); err != nil {
		return err
	}
	return g.Reload()
}

// TopicLoginPaused tells whether logins to a topic are paused after too many wrong passwords.
func (g *Guard) TopicLoginPaused(topic string) bool {
	g.strikeMu.Lock()
	defer g.strikeMu.Unlock()
	until, ok := g.topicPaused[topic]
	return ok && g.now().Before(until)
}

// WrongTopicPassword counts a failed topic login, per IP (over the limit → strike, see Allow) and
// per topic (over the limit → the topic's logins pause for 15 minutes).
func (g *Guard) WrongTopicPassword(ip netip.Addr, topic string) {
	g.Allow(g.OpenIP, ip, "wrong topic passwords", 1)
	if !g.OpenTopic.Allow(topic, 1) {
		g.strikeMu.Lock()
		g.topicPaused[topic] = g.now().Add(15 * time.Minute)
		g.strikeMu.Unlock()
		g.Activity("topic_paused", ip.String(), "logins to topic "+topic+" paused for 15 minutes")
		g.log.Warn("topic logins paused", "topic", topic)
	}
}

// Activity adds a line to the admin's activity list.
func (g *Guard) Activity(kind, ip, detail string) {
	if _, err := g.db.Exec(`INSERT INTO activity (at, kind, ip, detail) VALUES (?, ?, ?, ?)`,
		g.now().Unix(), kind, ip, detail); err != nil {
		g.log.Error("activity insert failed", "err", err)
	}
}

// Prune frees memory and writes the block hit counters; called by the cleanup job.
func (g *Guard) Prune() {
	for _, l := range []*Limiter{g.API, g.OpenIP, g.OpenTopic, g.Create, g.Post, g.UploadMB, g.AdminLogin} {
		l.Prune()
	}
	now := g.now()
	g.strikeMu.Lock()
	for ip, list := range g.strikes {
		if len(list) == 0 || now.Sub(list[len(list)-1]) > time.Hour {
			delete(g.strikes, ip)
		}
	}
	for k, t := range g.lastLogged {
		if now.Sub(t) > time.Minute {
			delete(g.lastLogged, k)
		}
	}
	for k, t := range g.topicPaused {
		if now.After(t) {
			delete(g.topicPaused, k)
		}
	}
	g.strikeMu.Unlock()

	g.mu.Lock()
	hits := g.hits
	g.hits = map[int64]int64{}
	g.mu.Unlock()
	for id, n := range hits {
		g.db.Exec(`UPDATE blocks SET hits = hits + ? WHERE id = ?`, n, id)
	}
	if err := g.Reload(); err != nil {
		g.log.Error("reload blocks failed", "err", err)
	}
	g.Geo.Prune()
}
