// Package config holds every setting, its default and its checks.
//
// Settings come in two groups:
//   - compose settings (Boot): read from environment variables only, because a wrong value could
//     lock the admin out (PUBLIC_URL, TRUSTED_PROXIES, the country filter, ...) or they only
//     matter at start-up;
//   - page settings: changed by the admin on the Settings page and stored in the database. Until a
//     value is saved there, the default applies. Environment variables for them are ignored.
//
// Load checks one full set of values; Lookup builds that set from the environment and the database.
// Live holds the active settings, which the admin page can replace while the app runs.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Rate is "N events per duration", written e.g. as "10/10m" or "30/1h".
type Rate struct {
	N   int
	Per time.Duration
}

func (r Rate) String() string { return fmt.Sprintf("%d/%s", r.N, shortDuration(r.Per)) }

// shortDuration writes 10m instead of Go's 10m0s, so a rate reads back the way it was typed.
func shortDuration(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return strconv.FormatInt(int64(d/(24*time.Hour)), 10) + "d"
	case d%time.Hour == 0:
		return strconv.FormatInt(int64(d/time.Hour), 10) + "h"
	case d%time.Minute == 0:
		return strconv.FormatInt(int64(d/time.Minute), 10) + "m"
	case d%time.Second == 0:
		return strconv.FormatInt(int64(d/time.Second), 10) + "s"
	}
	return d.String()
}

// Config holds every setting. The env tag names it; group and help describe it on the admin page.
// Fields without a group are compose settings (see Boot).
type Config struct {
	ListenAddr string `env:"LISTEN_ADDR"`
	PublicURL  string `env:"PUBLIC_URL"`
	DevEnv     bool   `env:"DEV_ENV"`
	TimeZone   *time.Location
	TZName     string `env:"TZ"`
	DBDir      string `env:"DB_DIR"`
	FilesDir   string `env:"FILES_DIR"`
	LogDir     string `env:"LOG_DIR"`
	SecretKey  string `env:"SECRET_KEY"` // (empty = generated and saved in DB_DIR)

	TrustedProxies []netip.Prefix `env:"TRUSTED_PROXIES"`

	SetupKey   string `env:"SETUP_KEY"`   // unlocks the first-run setup page while there is no admin
	AdminReset bool   `env:"ADMIN_RESET"` // delete the admin account at start-up (setup opens again)

	// Country filter: compose settings, because it also covers /admin, so a wrong list set on the
	// page could lock the admin out. Off unless both are set.
	GeoAPIURL        string   `env:"GEO_API_URL" help:"An ip2country service, e.g. http://ip2country/api/v2."`
	AllowedCountries []string `env:"ALLOWED_COUNTRIES" help:"Comma-separated country codes, e.g. SG,MY,US."`

	LogLevel          string `env:"LOG_LEVEL" group:"Site" help:"debug, info, warn or error."`
	LogRetentionDays  int    `env:"LOG_RETENTION_DAYS" group:"Site" help:"Days of log files to keep."`
	AdminSessionHours int    `env:"ADMIN_SESSION_HOURS" group:"Site" help:"Admin login length; renewed while you use it."`

	AllowTopicCreate     bool     `env:"ALLOW_TOPIC_CREATE" group:"Topics" help:"Off = only the admin can create topics."`
	RequireTopicPassword bool     `env:"REQUIRE_TOPIC_PASSWORD" group:"Topics" help:"On = every new topic needs a password."`
	TopicNameMin         int      `env:"TOPIC_NAME_MIN" group:"Topics" help:"Shortest topic name."`
	TopicNameMax         int      `env:"TOPIC_NAME_MAX" group:"Topics" help:"Longest topic name."`
	BannedWords          []string `env:"BANNED_WORDS" group:"Topics" help:"Comma-separated; not allowed in topic or author names. \"-\" = none."`
	TopicAccessDays      int      `env:"TOPIC_ACCESS_DAYS" group:"Topics" help:"How long a device stays let in to a password-protected topic."`
	EmptyTopicDeleteDays int      `env:"EMPTY_TOPIC_DELETE_DAYS" group:"Topics" help:"Delete topics empty for this many days. 0 = never (they are flagged here instead)."`

	MessageMaxChars            int   `env:"MESSAGE_MAX_CHARS" group:"Messages" help:"Longest message (after encryption for encrypted ones)."`
	AuthorNameMax              int   `env:"AUTHOR_NAME_MAX" group:"Messages" help:"Longest author name."`
	ExpiryChoices              []int `env:"EXPIRY_CHOICES" group:"Messages" help:"Expiry choices in minutes, comma-separated."` // (minutes)
	ExpiryDefault              int   `env:"EXPIRY_DEFAULT" group:"Messages" help:"Preselected expiry in minutes; must be one of the choices."`
	EncryptionPBKDF2Iterations int   `env:"ENCRYPTION_PBKDF2_ITERATIONS" group:"Messages" help:"Browser-side encryption strength for new encrypted messages."`

	MaxFileMB            int64 `env:"MAX_FILE_MB" group:"Files and images" help:"Largest single file. Keep nginx's client_max_body_size above it."`
	TopicMaxMB           int64 `env:"TOPIC_MAX_MB" group:"Files and images" help:"All files in one topic. 0 = no limit."`
	StorageMaxMB         int64 `env:"STORAGE_MAX_MB" group:"Files and images" help:"All files together. 0 = no limit."`
	MinFreeDiskMB        int64 `env:"MIN_FREE_DISK_MB" group:"Files and images" help:"Refuse uploads when the files volume has less free space."`
	ImageResize          bool  `env:"IMAGE_RESIZE" group:"Files and images" help:"Scale down large images."`
	ImageMaxPx           int   `env:"IMAGE_MAX_PX" group:"Files and images" help:"Longest side after resizing."`
	ImageJPEGQuality     int   `env:"IMAGE_JPEG_QUALITY" group:"Files and images" help:"Quality when re-saving JPEG (1-100)."`
	ImageStripMetadata   bool  `env:"IMAGE_STRIP_METADATA" group:"Files and images" help:"Remove EXIF (GPS, camera) from images."`
	ImageMaxSourceMPixel int   `env:"IMAGE_MAX_SOURCE_MEGAPIXELS" group:"Files and images" help:"Refuse images larger than this (megapixels)."`
	OrphanFileMinutes    int   `env:"ORPHAN_FILE_MINUTES" group:"Files and images" help:"Uploads never attached to a message are deleted after this."`

	CleanupIntervalMinutes int `env:"CLEANUP_INTERVAL_MINUTES" group:"Live updates and cleanup" help:"How often cleanup runs."`
	SSEPingSeconds         int `env:"SSE_PING_SECONDS" group:"Live updates and cleanup" help:"Keep-alive ping on live connections (new connections)."`
	SSEMaxPerIP            int `env:"SSE_MAX_PER_IP" group:"Live updates and cleanup" help:"Live connections per IP; the oldest is closed past this."`
	PollFallbackSeconds    int `env:"POLL_FALLBACK_SECONDS" group:"Live updates and cleanup" help:"Polling interval when live updates can't connect."`

	RateOpenPerIP    Rate `env:"RATE_OPEN_PER_IP" group:"Abuse protection" help:"Topic password attempts per IP (count/period: s, m, h, d)."`
	RateOpenPerTopic Rate `env:"RATE_OPEN_PER_TOPIC" group:"Abuse protection" help:"Wrong passwords per topic before its logins pause for 15 minutes."`
	RateCreateTopic  Rate `env:"RATE_CREATE_TOPIC" group:"Abuse protection" help:"New topics per IP."`
	RatePost         Rate `env:"RATE_POST" group:"Abuse protection" help:"Messages per IP."`
	RateUploadMB     Rate `env:"RATE_UPLOAD_MB" group:"Abuse protection" help:"Upload volume (MB) per IP."`
	RateAPI          Rate `env:"RATE_API" group:"Abuse protection" help:"All API calls per IP."`
	RateAdminLogin   Rate `env:"RATE_ADMIN_LOGIN" group:"Abuse protection" help:"Admin login (and setup key) attempts per IP."`

	AutoBlock               bool `env:"AUTO_BLOCK" group:"Abuse protection" help:"Block an IP that keeps hitting limits."`
	AutoBlockStrikes        int  `env:"AUTO_BLOCK_STRIKES" group:"Abuse protection" help:"Limit hits within an hour before a block."`
	BlockMinutes            int  `env:"BLOCK_MINUTES" group:"Abuse protection" help:"First block length; doubles each time."`
	AutoBlockPermanentAfter int  `env:"AUTO_BLOCK_PERMANENT_AFTER" group:"Abuse protection" help:"Blocks before an IP is blocked for good."`
}

// Boot lists the compose settings: read from the environment only, never from the page.
var Boot = map[string]bool{
	"LISTEN_ADDR": true, "PUBLIC_URL": true, "DEV_ENV": true, "TZ": true, "DB_DIR": true, "FILES_DIR": true,
	"LOG_DIR": true, "SECRET_KEY": true, "TRUSTED_PROXIES": true, "SETUP_KEY": true, "ADMIN_RESET": true,
	"GEO_API_URL": true, "ALLOWED_COUNTRIES": true,
}

// SetupKeyMin is the shortest SETUP_KEY accepted.
const SetupKeyMin = 16

// PageNames lists the page settings in the order of the Config struct.
func PageNames() []string {
	var out []string
	t := reflect.TypeOf(Config{})
	for i := 0; i < t.NumField(); i++ {
		if name := t.Field(i).Tag.Get("env"); name != "" && !Boot[name] {
			out = append(out, name)
		}
	}
	return out
}

// IsPage tells whether name is a page setting.
func IsPage(name string) bool { return slices.Contains(PageNames(), name) }

// Lookup reads compose settings from env and page settings from page (the database); a page
// setting that isn't in page uses its default.
func Lookup(env func(string) string, page map[string]string) func(string) string {
	return func(name string) string {
		if Boot[name] {
			return env(name)
		}
		return page[name]
	}
}

// IgnoredEnv lists page settings that are set in the environment, where they have no effect.
func IgnoredEnv(env func(string) string) []string {
	var out []string
	for _, name := range PageNames() {
		if strings.TrimSpace(env(name)) != "" {
			out = append(out, name)
		}
	}
	return out
}

// FieldError is one setting's problem.
type FieldError struct {
	Name string
	Msg  string
}

// Errors are all the problems found in one set of settings.
type Errors []FieldError

func (e Errors) Error() string {
	lines := make([]string, len(e))
	for i, f := range e {
		lines[i] = f.Name + " " + f.Msg
	}
	return strings.Join(lines, "\n")
}

// Map gives each setting's problems, joined, by name.
func (e Errors) Map() map[string]string {
	m := map[string]string{}
	for _, f := range e {
		if m[f.Name] != "" {
			m[f.Name] += "; "
		}
		m[f.Name] += f.Msg
	}
	return m
}

// PublicOrigin is "scheme://host" of PUBLIC_URL, or "" when it isn't set.
func (c *Config) PublicOrigin() string {
	if c.PublicURL == "" {
		return ""
	}
	u, err := url.Parse(c.PublicURL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// SetupKeyOK tells whether SETUP_KEY is set (Load already refused one that is too short).
func (c *Config) SetupKeyOK() bool { return c.SetupKey != "" }

const defaultPrivate = "127.0.0.0/8,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,::1/128,fc00::/7"

// Load reads and checks the settings through getenv. Problems are returned together as Errors.
func Load(getenv func(string) string) (*Config, error) {
	p := &parser{getenv: getenv}
	c := &Config{
		ListenAddr: p.str("LISTEN_ADDR", ":8080"),
		PublicURL:  strings.TrimRight(p.str("PUBLIC_URL", ""), "/"),
		DevEnv:     p.boolean("DEV_ENV", false),
		TZName:     p.str("TZ", "Asia/Singapore"),
		DBDir:      p.str("DB_DIR", "/data/db"),
		FilesDir:   p.str("FILES_DIR", "/data/files"),
		LogDir:     p.str("LOG_DIR", "/data/logs"),
		SecretKey:  p.str("SECRET_KEY", ""),

		TrustedProxies: p.prefixes("TRUSTED_PROXIES", defaultPrivate),

		SetupKey:   p.str("SETUP_KEY", ""),
		AdminReset: p.boolean("ADMIN_RESET", false),

		LogLevel:          strings.ToLower(p.str("LOG_LEVEL", "info")),
		LogRetentionDays:  p.integer("LOG_RETENTION_DAYS", 30, 1, 3650),
		AdminSessionHours: p.integer("ADMIN_SESSION_HOURS", 12, 1, 24*30),

		AllowTopicCreate:     p.boolean("ALLOW_TOPIC_CREATE", true),
		RequireTopicPassword: p.boolean("REQUIRE_TOPIC_PASSWORD", false),
		TopicNameMin:         p.integer("TOPIC_NAME_MIN", 3, 1, 64),
		TopicNameMax:         p.integer("TOPIC_NAME_MAX", 32, 1, 64),
		BannedWords:          p.list("BANNED_WORDS", "admin,owner,support,login,site,quickshare", true),
		TopicAccessDays:      p.integer("TOPIC_ACCESS_DAYS", 30, 1, 3650),
		EmptyTopicDeleteDays: p.integer("EMPTY_TOPIC_DELETE_DAYS", 0, 0, 36500),

		MessageMaxChars:            p.integer("MESSAGE_MAX_CHARS", 50000, 1, 5_000_000),
		AuthorNameMax:              p.integer("AUTHOR_NAME_MAX", 32, 1, 200),
		ExpiryChoices:              p.ints("EXPIRY_CHOICES", "5,60,1440,2880,10080,43200,129600,525960,5259600"),
		ExpiryDefault:              p.integer("EXPIRY_DEFAULT", 43200, 1, 1<<31-1),
		EncryptionPBKDF2Iterations: p.integer("ENCRYPTION_PBKDF2_ITERATIONS", 600000, 100000, 10_000_000),

		MaxFileMB:            int64(p.integer("MAX_FILE_MB", 100, 1, 1<<20)),
		TopicMaxMB:           int64(p.integer("TOPIC_MAX_MB", 1024, 0, 1<<30)),
		StorageMaxMB:         int64(p.integer("STORAGE_MAX_MB", 10240, 0, 1<<30)),
		MinFreeDiskMB:        int64(p.integer("MIN_FREE_DISK_MB", 1024, 0, 1<<30)),
		ImageResize:          p.boolean("IMAGE_RESIZE", true),
		ImageMaxPx:           p.integer("IMAGE_MAX_PX", 1024, 16, 20000),
		ImageJPEGQuality:     p.integer("IMAGE_JPEG_QUALITY", 85, 1, 100),
		ImageStripMetadata:   p.boolean("IMAGE_STRIP_METADATA", true),
		ImageMaxSourceMPixel: p.integer("IMAGE_MAX_SOURCE_MEGAPIXELS", 50, 1, 1000),
		OrphanFileMinutes:    p.integer("ORPHAN_FILE_MINUTES", 60, 1, 7*24*60),

		CleanupIntervalMinutes: p.integer("CLEANUP_INTERVAL_MINUTES", 5, 1, 24*60),
		SSEPingSeconds:         p.integer("SSE_PING_SECONDS", 25, 5, 600),
		SSEMaxPerIP:            p.integer("SSE_MAX_PER_IP", 20, 1, 10000),
		PollFallbackSeconds:    p.integer("POLL_FALLBACK_SECONDS", 30, 5, 3600),

		RateOpenPerIP:    p.rate("RATE_OPEN_PER_IP", "10/10m"),
		RateOpenPerTopic: p.rate("RATE_OPEN_PER_TOPIC", "30/1h"),
		RateCreateTopic:  p.rate("RATE_CREATE_TOPIC", "10/1h"),
		RatePost:         p.rate("RATE_POST", "30/1m"),
		RateUploadMB:     p.rate("RATE_UPLOAD_MB", "2048/1h"),
		RateAPI:          p.rate("RATE_API", "600/1m"),
		RateAdminLogin:   p.rate("RATE_ADMIN_LOGIN", "5/15m"),

		AutoBlock:               p.boolean("AUTO_BLOCK", true),
		AutoBlockStrikes:        p.integer("AUTO_BLOCK_STRIKES", 5, 1, 10000),
		BlockMinutes:            p.integer("BLOCK_MINUTES", 60, 1, 525600),
		AutoBlockPermanentAfter: p.integer("AUTO_BLOCK_PERMANENT_AFTER", 5, 1, 1000),

		GeoAPIURL:        strings.TrimRight(p.str("GEO_API_URL", ""), "/"),
		AllowedCountries: p.list("ALLOWED_COUNTRIES", "", false),
	}
	for i, cc := range c.AllowedCountries {
		c.AllowedCountries[i] = strings.ToUpper(cc)
	}

	loc, err := time.LoadLocation(c.TZName)
	if err != nil {
		p.fail("TZ", err.Error())
		loc = time.UTC
	}
	c.TimeZone = loc

	if c.TopicNameMin > c.TopicNameMax {
		p.fail("TOPIC_NAME_MIN", "is larger than TOPIC_NAME_MAX")
	}
	if len(c.ExpiryChoices) == 0 {
		p.fail("EXPIRY_CHOICES", "needs at least one value")
	}
	for _, m := range c.ExpiryChoices {
		if m <= 0 {
			p.fail("EXPIRY_CHOICES", "values must be positive minutes")
			break
		}
	}
	slices.Sort(c.ExpiryChoices)
	c.ExpiryChoices = slices.Compact(c.ExpiryChoices)
	if !slices.Contains(c.ExpiryChoices, c.ExpiryDefault) {
		p.fail("EXPIRY_DEFAULT", "must be one of EXPIRY_CHOICES")
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			p.fail("PUBLIC_URL", "must look like https://share.example.com")
		}
	}
	if c.GeoAPIURL != "" {
		u, err := url.Parse(c.GeoAPIURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			p.fail("GEO_API_URL", "must look like http://ip2country/api/v2")
		}
	}
	if c.SetupKey != "" && len(c.SetupKey) < SetupKeyMin {
		p.fail("SETUP_KEY", fmt.Sprintf("must be at least %d characters (use a long random string)", SetupKeyMin))
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		p.fail("LOG_LEVEL", "must be debug, info, warn or error")
	}

	if len(p.errs) > 0 {
		return nil, p.errs
	}
	return c, nil
}

// Defaults is the configuration with nothing set.
func Defaults() *Config {
	c, err := Load(func(string) string { return "" })
	if err != nil {
		panic("config defaults don't load: " + err.Error())
	}
	return c
}

type parser struct {
	getenv func(string) string
	errs   Errors
}

func (p *parser) fail(name, msg string) { p.errs = append(p.errs, FieldError{Name: name, Msg: msg}) }

func (p *parser) str(name, def string) string {
	if v := strings.TrimSpace(p.getenv(name)); v != "" {
		return v
	}
	return def
}

func (p *parser) boolean(name string, def bool) bool {
	v := strings.ToLower(p.str(name, ""))
	switch v {
	case "":
		return def
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	p.fail(name, "must be true or false")
	return def
}

func (p *parser) integer(name string, def, lo, hi int) int {
	v := p.str(name, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		p.fail(name, fmt.Sprintf("must be a whole number from %d to %d", lo, hi))
		return def
	}
	return n
}

func (p *parser) list(name, def string, lower bool) []string {
	v := p.str(name, def)
	if strings.TrimSpace(p.getenv(name)) == "-" { // "-" = explicitly empty
		v = ""
	}
	var out []string
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if lower {
			s = strings.ToLower(s)
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (p *parser) ints(name, def string) []int {
	var out []int
	for _, s := range p.list(name, def, false) {
		n, err := strconv.Atoi(s)
		if err != nil {
			p.fail(name, "must be a comma-separated list of whole numbers")
			return nil
		}
		out = append(out, n)
	}
	return out
}

func (p *parser) prefixes(name, def string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range p.list(name, def, false) {
		pf, err := ParsePrefix(s)
		if err != nil {
			p.fail(name, fmt.Sprintf("has a bad IP or CIDR %q", s))
			continue
		}
		out = append(out, pf)
	}
	return out
}

func (p *parser) rate(name, def string) Rate {
	r, err := ParseRate(p.str(name, def))
	if err != nil {
		p.fail(name, err.Error())
		r, _ = ParseRate(def)
	}
	return r
}

// ParsePrefix accepts a CIDR or a single IP (made into a /32 or /128).
func ParsePrefix(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		pf, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		return pf.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// ParseRate reads "N/duration" such as "10/10m", "30/1h", "600/1m" or "5/1d".
func ParseRate(s string) (Rate, error) {
	n, per, ok := strings.Cut(strings.TrimSpace(s), "/")
	if !ok {
		return Rate{}, fmt.Errorf(`must look like "10/10m"`)
	}
	count, err := strconv.Atoi(strings.TrimSpace(n))
	if err != nil || count < 1 {
		return Rate{}, fmt.Errorf(`must look like "10/10m" (count of at least 1)`)
	}
	per = strings.TrimSpace(per)
	var d time.Duration
	if days, ok := strings.CutSuffix(per, "d"); ok {
		k, err := strconv.Atoi(days)
		if err != nil || k < 1 {
			return Rate{}, fmt.Errorf(`must look like "10/10m" (duration such as 30s, 10m, 1h, 1d)`)
		}
		d = time.Duration(k) * 24 * time.Hour
	} else if d, err = time.ParseDuration(per); err != nil || d <= 0 {
		return Rate{}, fmt.Errorf(`must look like "10/10m" (duration such as 30s, 10m, 1h, 1d)`)
	}
	return Rate{N: count, Per: d}, nil
}

// Setting is one setting as the admin's Settings page shows it.
type Setting struct {
	Name     string `json:"name"`
	Value    string `json:"value"`   // active value, written the way it is typed
	Default  string `json:"default"` // value with nothing set
	Group    string `json:"group"`   // "" for compose settings
	Help     string `json:"help"`
	Type     string `json:"type"`     // bool, number or text
	Editable bool   `json:"editable"` // page setting (false: set in docker-compose.yml)
	Saved    bool   `json:"saved"`    // a value is saved on the page (otherwise the default applies)
}

var secretSettings = map[string]bool{"SECRET_KEY": true, "SETUP_KEY": true}

// Settings lists every setting with its active and default value; secrets show only whether they
// are set. saved holds the page values stored in the database.
func (c *Config) Settings(saved map[string]string) []Setting {
	def := Defaults()
	v, dv := reflect.ValueOf(c).Elem(), reflect.ValueOf(def).Elem()
	t := v.Type()
	var out []Setting
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := f.Tag.Get("env")
		if name == "" {
			continue
		}
		s := Setting{
			Name: name, Value: format(v.Field(i).Interface()), Default: format(dv.Field(i).Interface()),
			Group: f.Tag.Get("group"), Help: f.Tag.Get("help"), Editable: !Boot[name],
		}
		_, s.Saved = saved[name]
		if f.Type.Kind() == reflect.Slice && s.Value == "" && s.Default != "" {
			s.Value = "-" // empty on purpose ("" would mean the default)
		}
		switch f.Type.Kind() {
		case reflect.Bool:
			s.Type = "bool"
		case reflect.Int, reflect.Int64:
			s.Type = "number"
		default:
			s.Type = "text"
		}
		if secretSettings[name] {
			s.Value = map[bool]string{true: "(set)", false: "(not set)"}[s.Value != ""]
			s.Default = ""
		}
		out = append(out, s)
	}
	return out
}

// format writes a setting value the way it would be typed.
func format(v any) string {
	switch f := v.(type) {
	case []string:
		return strings.Join(f, ",")
	case []int:
		parts := make([]string, len(f))
		for j, n := range f {
			parts[j] = strconv.Itoa(n)
		}
		return strings.Join(parts, ",")
	case []netip.Prefix:
		parts := make([]string, len(f))
		for j, p := range f {
			parts[j] = p.String()
		}
		return strings.Join(parts, ",")
	}
	return fmt.Sprint(v)
}

// Live holds the active settings. Readers call Get for each use; the admin page calls Set.
type Live struct{ p atomic.Pointer[Config] }

// NewLive starts with c.
func NewLive(c *Config) *Live {
	l := &Live{}
	l.p.Store(c)
	return l
}

func (l *Live) Get() *Config  { return l.p.Load() }
func (l *Live) Set(c *Config) { l.p.Store(c) }
