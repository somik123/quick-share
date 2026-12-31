// Package httpapi is the HTTP side: routes, middleware (security headers, client IP, blocks,
// country filter, rate limit, CSRF), the JSON API, live updates and the static frontend.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/config"
	"github.com/somik123/quick-share/backend/internal/guard"
	"github.com/somik123/quick-share/backend/internal/live"
	"github.com/somik123/quick-share/backend/internal/logs"
	"github.com/somik123/quick-share/backend/internal/store"
)

// App holds everything the handlers need.
type App struct {
	Cfg    *config.Live        // active settings (the Settings page replaces them)
	Env    func(string) string // environment, for the compose settings when page settings change
	Level  *slog.LevelVar      // log level, changed with LOG_LEVEL (nil = not changeable)
	Store  *store.Store
	Guard  *guard.Guard
	Hub    *live.Hub
	Signer *auth.Signer
	Log    *slog.Logger
	Now    func() time.Time
	Static fs.FS // built frontend; nil or empty = API only

	// DiskFree returns free bytes on the files volume (-1 = unknown).
	DiskFree func(path string) int64

	acct    atomic.Pointer[store.AdminAccount] // cached admin account (nil = none yet)
	setupMu sync.Mutex                         // one setup or settings change at a time
}

// cfg is the active settings; read it again for each use.
func (a *App) cfg() *config.Config { return a.Cfg.Get() }

// account is the admin account, or nil before setup.
func (a *App) account() *store.AdminAccount { return a.acct.Load() }

// LoadAccount reads the admin account into the cache (at start and after every change).
func (a *App) LoadAccount() error {
	acc, err := a.Store.GetAdminAccount()
	if errors.Is(err, store.ErrNotFound) {
		a.acct.Store(nil)
		return nil
	}
	if err != nil {
		return err
	}
	a.acct.Store(acc)
	return nil
}

// Apply makes cfg the active settings and passes them to the parts that keep their own copy.
func (a *App) Apply(cfg *config.Config) {
	a.Cfg.Set(cfg)
	a.Guard.Apply(cfg)
	a.Hub.SetLimits(time.Duration(cfg.SSEPingSeconds)*time.Second, cfg.SSEMaxPerIP)
	if a.Level != nil {
		a.Level.Set(logs.Level(cfg.LogLevel))
	}
}

type ctxKey int

const ipKey ctxKey = 1

func clientIP(r *http.Request) netip.Addr {
	ip, _ := r.Context().Value(ipKey).(netip.Addr)
	return ip
}

// Handler builds the whole HTTP handler.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/config", a.getConfig)

	mux.HandleFunc("POST /api/topics", a.createTopic)
	mux.HandleFunc("GET /api/topics/{name}/info", a.topicInfo)
	mux.HandleFunc("POST /api/topics/{name}/open", a.openTopic)
	mux.HandleFunc("POST /api/topics/{name}/close", a.closeTopic)
	mux.HandleFunc("GET /api/topics/{name}/messages", a.listMessages)
	mux.HandleFunc("POST /api/topics/{name}/messages", a.postMessage)
	mux.HandleFunc("DELETE /api/topics/{name}/messages/{id}", a.deleteMessage)
	mux.HandleFunc("POST /api/topics/{name}/files", a.uploadFile)
	mux.HandleFunc("GET /api/topics/{name}/files/{id}", a.downloadFile)
	mux.HandleFunc("GET /api/topics/{name}/events", a.events)

	a.adminRoutes(mux)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "No such API endpoint.")
	})
	mux.HandleFunc("/", a.static)

	return a.recoverer(a.securityHeaders(a.withClientIP(a.gate(mux))))
}

// recoverer turns a panic into a 500 and a log line.
func (a *App) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				a.Log.Error("panic", "path", r.URL.Path, "err", v, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "server_error", "Something went wrong.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

const appCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"font-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; " +
	"form-action 'self'"

func (a *App) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", appCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (a *App) withClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := guard.ClientIP(r, a.cfg().TrustedProxies)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ipKey, ip)))
	})
}

// gate applies, in order: block list, country filter, the general API rate limit, request size
// for JSON bodies, and the CSRF checks for anything that changes state.
func (a *App) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		ip := clientIP(r)
		if a.Guard.Blocked(ip) {
			writeError(w, http.StatusForbidden, "blocked", "Access from your address is blocked.")
			return
		}
		if !a.Guard.Exempt(ip) && !a.Guard.Geo.Allowed(ip) {
			writeError(w, http.StatusForbidden, "country", "This service isn't available in your country.")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if !a.Guard.Allow(a.Guard.API, ip, "API requests", 1) {
				tooMany(w, a.Guard.API.RetryAfter(ip.String()))
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				if msg := a.csrfProblem(r); msg != "" {
					writeError(w, http.StatusForbidden, "csrf", msg)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// csrfProblem returns why a state-changing request is refused ("" = fine). The frontend always
// sends X-Requested-With, which a cross-site form can't; and the Origin, when the browser sends one,
// must be this site.
func (a *App) csrfProblem(r *http.Request) string {
	if r.Header.Get("X-Requested-With") != "quick-share" {
		return "Missing X-Requested-With header."
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return ""
	}
	if want := a.cfg().PublicOrigin(); want != "" {
		if !strings.EqualFold(origin, want) {
			return "Request from another site."
		}
		return ""
	}
	u, err := url.Parse(origin)
	if err != nil || !strings.EqualFold(u.Host, r.Host) {
		return "Request from another site."
	}
	return ""
}

// static serves the built frontend; unknown paths get index.html (the app's own router handles them).
func (a *App) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method", "Method not allowed.")
		return
	}
	if a.Static == nil {
		http.Error(w, "frontend not built", http.StatusServiceUnavailable)
		return
	}
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p != "" && p != "index.html" {
		if f, err := a.Static.Open(p); err == nil {
			st, err := f.Stat()
			f.Close()
			if err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, a.Static, p)
				return
			}
		}
		if strings.HasPrefix(p, "assets/") { // a missing asset is a real 404, not the app
			http.NotFound(w, r)
			return
		}
	}
	index, err := fs.ReadFile(a.Static, "index.html")
	if err != nil {
		http.Error(w, "frontend not built", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(index)
}

// --- JSON helpers ---

type apiError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, apiError{Error: code, Message: msg})
}

func tooMany(w http.ResponseWriter, retry time.Duration) {
	secs := int(retry.Seconds()) + 1
	w.Header().Set("Retry-After", itoa(secs))
	writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests. Try again in "+humanSeconds(secs)+".")
}

func humanSeconds(s int) string {
	switch {
	case s < 90:
		return itoa(s) + " seconds"
	case s < 5400:
		return itoa((s+59)/60) + " minutes"
	default:
		return itoa((s+3599)/3600) + " hours"
	}
}

// readJSON decodes a JSON body of at most 1 MB into v (unknown fields are refused).
func readJSON(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) bool {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "content_type", "Send JSON (Content-Type: application/json).")
		return false
	}
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(30 * time.Second))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Request is too large.")
		} else {
			writeError(w, http.StatusBadRequest, "bad_json", "Request body isn't valid JSON for this endpoint.")
		}
		return false
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "bad_json", "Only one JSON object is allowed.")
		return false
	}
	return true
}

func itoa(n int) string { return strconv.Itoa(n) }

func (a *App) serverError(w http.ResponseWriter, r *http.Request, err error) {
	a.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "server_error", "Something went wrong.")
}

// HasAccount tells whether the admin account has been set up.
func (a *App) HasAccount() bool { return a.account() != nil }
