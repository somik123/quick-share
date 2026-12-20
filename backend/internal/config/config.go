// Package config reads every setting from environment variables. Each one has a default, so the
// app starts with an empty environment; README.md lists them all.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Rate is "N events per duration", written in env vars as e.g. "10/10m" or "30/1h".
type Rate struct {
	N   int
	Per time.Duration
}

func (r Rate) String() string { return fmt.Sprintf("%d/%s", r.N, r.Per) }

// Config holds every setting. The env tag names the variable each field is read from.
type Config struct {
	ListenAddr string `env:"LISTEN_ADDR"`
	PublicURL  string `env:"PUBLIC_URL"`
	DevEnv     bool   `env:"DEV_ENV"`
	TimeZone   *time.Location
	TZName     string `env:"TZ"`

	LogLevel         string `env:"LOG_LEVEL"`
	LogRetentionDays int    `env:"LOG_RETENTION_DAYS"`
	DBDir            string `env:"DB_DIR"`
	FilesDir         string `env:"FILES_DIR"`
	LogDir           string `env:"LOG_DIR"`
	SecretKey        string `env:"SECRET_KEY"` // (empty = generated and saved in DB_DIR)

	AdminUsername     string `env:"ADMIN_USERNAME"`
	AdminPassword     string `env:"ADMIN_PASSWORD"` // (plain or $argon2id$ hash)
	AdminTOTPSecret   string `env:"ADMIN_TOTP_SECRET"`
	AdminSessionHours int    `env:"ADMIN_SESSION_HOURS"`

	AllowTopicCreate     bool     `env:"ALLOW_TOPIC_CREATE"`
	RequireTopicPassword bool     `env:"REQUIRE_TOPIC_PASSWORD"`
	TopicNameMin         int      `env:"TOPIC_NAME_MIN"`
	TopicNameMax         int      `env:"TOPIC_NAME_MAX"`
	BannedWords          []string `env:"BANNED_WORDS"`
	TopicAccessDays      int      `env:"TOPIC_ACCESS_DAYS"`

	MessageMaxChars int   `env:"MESSAGE_MAX_CHARS"`
	AuthorNameMax   int   `env:"AUTHOR_NAME_MAX"`
	ExpiryChoices   []int `env:"EXPIRY_CHOICES"` // (minutes)
	ExpiryDefault   int   `env:"EXPIRY_DEFAULT"` // (minutes)

	MaxFileMB     int64 `env:"MAX_FILE_MB"`
	TopicMaxMB    int64 `env:"TOPIC_MAX_MB"`   // (0 = no limit)
	StorageMaxMB  int64 `env:"STORAGE_MAX_MB"` // (0 = no limit)
	MinFreeDiskMB int64 `env:"MIN_FREE_DISK_MB"`

	ImageResize          bool `env:"IMAGE_RESIZE"`
	ImageMaxPx           int  `env:"IMAGE_MAX_PX"`
	ImageJPEGQuality     int  `env:"IMAGE_JPEG_QUALITY"`
	ImageStripMetadata   bool `env:"IMAGE_STRIP_METADATA"`
	ImageMaxSourceMPixel int  `env:"IMAGE_MAX_SOURCE_MEGAPIXELS"`

	OrphanFileMinutes      int `env:"ORPHAN_FILE_MINUTES"`
	EmptyTopicDeleteDays   int `env:"EMPTY_TOPIC_DELETE_DAYS"` // (0 = never)
	CleanupIntervalMinutes int `env:"CLEANUP_INTERVAL_MINUTES"`

	EncryptionPBKDF2Iterations int `env:"ENCRYPTION_PBKDF2_ITERATIONS"`

	SSEPingSeconds      int `env:"SSE_PING_SECONDS"`
	SSEMaxPerIP         int `env:"SSE_MAX_PER_IP"`
	PollFallbackSeconds int `env:"POLL_FALLBACK_SECONDS"`

	TrustedProxies []netip.Prefix `env:"TRUSTED_PROXIES"`
	IPAllowlist    []netip.Prefix `env:"IP_ALLOWLIST"`

	RateOpenPerIP    Rate `env:"RATE_OPEN_PER_IP"`    // (wrong topic passwords)
	RateOpenPerTopic Rate `env:"RATE_OPEN_PER_TOPIC"` // (wrong passwords per topic → logins paused)
	RateCreateTopic  Rate `env:"RATE_CREATE_TOPIC"`
	RatePost         Rate `env:"RATE_POST"`
	RateUploadMB     Rate `env:"RATE_UPLOAD_MB"`
	RateAPI          Rate `env:"RATE_API"`
	RateAdminLogin   Rate `env:"RATE_ADMIN_LOGIN"`

	AutoBlock               bool `env:"AUTO_BLOCK"`
	AutoBlockStrikes        int  `env:"AUTO_BLOCK_STRIKES"`
	BlockMinutes            int  `env:"BLOCK_MINUTES"`
	AutoBlockPermanentAfter int  `env:"AUTO_BLOCK_PERMANENT_AFTER"`

	GeoAPIURL        string   `env:"GEO_API_URL"`
	AllowedCountries []string `env:"ALLOWED_COUNTRIES"`
}

// AdminEnabled is true when an admin account is configured.
func (c *Config) AdminEnabled() bool { return c.AdminUsername != "" && c.AdminPassword != "" }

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

const defaultPrivate = "127.0.0.0/8,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,::1/128,fc00::/7"

// Load reads the settings through getenv (os.Getenv in the app, a map in tests).
func Load(getenv func(string) string) (*Config, error) {
	p := &parser{getenv: getenv}
	c := &Config{
		ListenAddr: p.str("LISTEN_ADDR", ":8080"),
		PublicURL:  strings.TrimRight(p.str("PUBLIC_URL", ""), "/"),
		DevEnv:     p.boolean("DEV_ENV", false),
		TZName:     p.str("TZ", "Asia/Singapore"),

		LogLevel:         strings.ToLower(p.str("LOG_LEVEL", "info")),
		LogRetentionDays: p.integer("LOG_RETENTION_DAYS", 30, 1, 3650),
		DBDir:            p.str("DB_DIR", "/data/db"),
		FilesDir:         p.str("FILES_DIR", "/data/files"),
		LogDir:           p.str("LOG_DIR", "/data/logs"),
		SecretKey:        p.str("SECRET_KEY", ""),

		AdminUsername:     p.str("ADMIN_USERNAME", ""),
		AdminPassword:     p.str("ADMIN_PASSWORD", ""),
		AdminTOTPSecret:   strings.ToUpper(strings.ReplaceAll(p.str("ADMIN_TOTP_SECRET", ""), " ", "")),
		AdminSessionHours: p.integer("ADMIN_SESSION_HOURS", 12, 1, 24*30),

		AllowTopicCreate:     p.boolean("ALLOW_TOPIC_CREATE", true),
		RequireTopicPassword: p.boolean("REQUIRE_TOPIC_PASSWORD", false),
		TopicNameMin:         p.integer("TOPIC_NAME_MIN", 3, 1, 64),
		TopicNameMax:         p.integer("TOPIC_NAME_MAX", 32, 1, 64),
		BannedWords:          p.list("BANNED_WORDS", "admin,owner,support,login,site,quickshare", true),
		TopicAccessDays:      p.integer("TOPIC_ACCESS_DAYS", 30, 1, 3650),

		MessageMaxChars: p.integer("MESSAGE_MAX_CHARS", 50000, 1, 5_000_000),
		AuthorNameMax:   p.integer("AUTHOR_NAME_MAX", 32, 1, 200),
		ExpiryChoices:   p.ints("EXPIRY_CHOICES", "5,60,1440,2880,10080,43200,129600,525960,5259600"),
		ExpiryDefault:   p.integer("EXPIRY_DEFAULT", 43200, 1, 1<<31-1),

		MaxFileMB:     int64(p.integer("MAX_FILE_MB", 100, 1, 1<<20)),
		TopicMaxMB:    int64(p.integer("TOPIC_MAX_MB", 1024, 0, 1<<30)),
		StorageMaxMB:  int64(p.integer("STORAGE_MAX_MB", 10240, 0, 1<<30)),
		MinFreeDiskMB: int64(p.integer("MIN_FREE_DISK_MB", 1024, 0, 1<<30)),

		ImageResize:          p.boolean("IMAGE_RESIZE", true),
		ImageMaxPx:           p.integer("IMAGE_MAX_PX", 1024, 16, 20000),
		ImageJPEGQuality:     p.integer("IMAGE_JPEG_QUALITY", 85, 1, 100),
		ImageStripMetadata:   p.boolean("IMAGE_STRIP_METADATA", true),
		ImageMaxSourceMPixel: p.integer("IMAGE_MAX_SOURCE_MEGAPIXELS", 50, 1, 1000),

		OrphanFileMinutes:      p.integer("ORPHAN_FILE_MINUTES", 60, 1, 7*24*60),
		EmptyTopicDeleteDays:   p.integer("EMPTY_TOPIC_DELETE_DAYS", 0, 0, 36500),
		CleanupIntervalMinutes: p.integer("CLEANUP_INTERVAL_MINUTES", 5, 1, 24*60),

		EncryptionPBKDF2Iterations: p.integer("ENCRYPTION_PBKDF2_ITERATIONS", 600000, 100000, 10_000_000),

		SSEPingSeconds:      p.integer("SSE_PING_SECONDS", 25, 5, 600),
		SSEMaxPerIP:         p.integer("SSE_MAX_PER_IP", 20, 1, 10000),
		PollFallbackSeconds: p.integer("POLL_FALLBACK_SECONDS", 30, 5, 3600),

		TrustedProxies: p.prefixes("TRUSTED_PROXIES", defaultPrivate),
		IPAllowlist:    p.prefixes("IP_ALLOWLIST", ""),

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
	if c.AdminTOTPSecret != "" && c.AdminUsername == "" {
		p.fail("ADMIN_TOTP_SECRET", "is set but ADMIN_USERNAME is empty")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		p.fail("LOG_LEVEL", "must be debug, info, warn or error")
	}

	if len(p.errs) > 0 {
		return nil, errors.Join(p.errs...)
	}
	return c, nil
}

type parser struct {
	getenv func(string) string
	errs   []error
}

func (p *parser) fail(name, msg string) { p.errs = append(p.errs, fmt.Errorf("%s %s", name, msg)) }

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
	if p.getenv(name) == "-" { // "-" = explicitly empty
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

// ParseRate reads "N/duration" such as "10/10m", "30/1h" or "600/1m".
func ParseRate(s string) (Rate, error) {
	n, per, ok := strings.Cut(strings.TrimSpace(s), "/")
	if !ok {
		return Rate{}, errors.New(`must look like "10/10m"`)
	}
	count, err := strconv.Atoi(n)
	if err != nil || count < 1 {
		return Rate{}, errors.New(`must look like "10/10m" (count of at least 1)`)
	}
	d, err := time.ParseDuration(per)
	if err != nil || d <= 0 {
		return Rate{}, errors.New(`must look like "10/10m" (duration such as 30s, 10m, 1h)`)
	}
	return Rate{N: count, Per: d}, nil
}

// Setting is one env var and its active value, for the admin's settings page.
type Setting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

var secretSettings = map[string]bool{"SECRET_KEY": true, "ADMIN_PASSWORD": true, "ADMIN_TOTP_SECRET": true}

// Settings lists every env var with its active value; secrets show only whether they are set.
func (c *Config) Settings() []Setting {
	var out []Setting
	v := reflect.ValueOf(c).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		name := t.Field(i).Tag.Get("env")
		if name == "" {
			continue
		}
		var val string
		switch f := v.Field(i).Interface().(type) {
		case []string:
			val = strings.Join(f, ",")
		case []int:
			parts := make([]string, len(f))
			for j, n := range f {
				parts[j] = strconv.Itoa(n)
			}
			val = strings.Join(parts, ",")
		case []netip.Prefix:
			parts := make([]string, len(f))
			for j, p := range f {
				parts[j] = p.String()
			}
			val = strings.Join(parts, ",")
		default:
			val = fmt.Sprint(f)
		}
		if secretSettings[name] {
			if val != "" {
				val = "(set)"
			} else {
				val = "(not set)"
			}
		}
		out = append(out, Setting{Name: name, Value: val})
	}
	return out
}
