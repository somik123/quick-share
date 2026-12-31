package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/config"
	"github.com/somik123/quick-share/backend/internal/store"
)

// First-run setup, the admin's own account, and the Settings page.
//
// Setup: while there is no admin account, someone who knows SETUP_KEY (docker-compose.yml) can
// create it. Wrong keys count against RATE_ADMIN_LOGIN like wrong passwords (and lead to blocks).

const (
	adminPasswordMin = 12
	adminUsernameMax = 40
	totpIssuer       = "quick-share"
)

func (a *App) accountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/setup", a.setupState)
	mux.HandleFunc("POST /api/setup/check", a.setupCheck)
	mux.HandleFunc("POST /api/setup/totp", a.setupTOTP)
	mux.HandleFunc("POST /api/setup", a.setupFinish)

	mux.HandleFunc("PUT /api/admin/account/password", a.admin(a.accountPassword))
	mux.HandleFunc("POST /api/admin/account/totp/new", a.admin(a.accountNewTOTP))
	mux.HandleFunc("PUT /api/admin/account/totp", a.admin(a.accountSetTOTP))

	mux.HandleFunc("GET /api/admin/settings", a.admin(a.adminSettings))
	mux.HandleFunc("PUT /api/admin/settings", a.admin(a.adminSaveSettings))
}

// --- setup ---

func (a *App) setupState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"needed":       a.account() == nil,
		"key_set":      a.cfg().SetupKeyOK(),
		"reset_on":     a.cfg().AdminReset,
		"password_min": adminPasswordMin,
	})
}

// setupAllowed answers and returns false unless setup is open and key is SETUP_KEY.
func (a *App) setupAllowed(w http.ResponseWriter, r *http.Request, key string) bool {
	if a.account() != nil {
		writeError(w, http.StatusConflict, "already_set_up", "The admin account already exists. Log in instead.")
		return false
	}
	if !a.cfg().SetupKeyOK() {
		writeError(w, http.StatusForbidden, "no_setup_key",
			"Setup is locked: set SETUP_KEY in docker-compose.yml and restart the container.")
		return false
	}
	ip := clientIP(r)
	if !a.Guard.AdminLogin.Check(ip.String(), 1) && !a.Guard.Exempt(ip) {
		tooMany(w, a.Guard.AdminLogin.RetryAfter(ip.String()))
		return false
	}
	if !auth.EqualStrings(key, a.cfg().SetupKey) {
		a.Guard.Allow(a.Guard.AdminLogin, ip, "admin logins", 1)
		a.Guard.Activity("admin_login_failed", ip.String(), "wrong setup key")
		a.Log.Warn("wrong setup key", "ip", ip.String())
		writeError(w, http.StatusForbidden, "bad_key", "That isn't the setup key.")
		return false
	}
	return true
}

type setupKeyRequest struct {
	Key string `json:"key"`
}

func (a *App) setupCheck(w http.ResponseWriter, r *http.Request) {
	var req setupKeyRequest
	if !readJSON(w, r, &req, 8<<10) || !a.setupAllowed(w, r, req.Key) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setupTOTP makes a new second-factor secret to show during setup (nothing is stored yet).
func (a *App) setupTOTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key      string `json:"key"`
		Username string `json:"username"`
	}
	if !readJSON(w, r, &req, 8<<10) || !a.setupAllowed(w, r, req.Key) {
		return
	}
	writeJSON(w, http.StatusOK, newTOTP(req.Username))
}

func newTOTP(username string) map[string]string {
	if strings.TrimSpace(username) == "" {
		username = "admin"
	}
	secret := auth.NewTOTPSecret()
	return map[string]string{"secret": secret, "link": auth.TOTPURL(secret, truncate(username, adminUsernameMax), totpIssuer)}
}

type setupRequest struct {
	Key        string `json:"key"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	TOTPSecret string `json:"totp_secret"`
	Code       string `json:"code"`
}

func (a *App) setupFinish(w http.ResponseWriter, r *http.Request) {
	var req setupRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	if !a.setupAllowed(w, r, req.Key) {
		return
	}
	username, msg := cleanUsername(req.Username)
	if msg != "" {
		writeError(w, http.StatusBadRequest, "bad_username", msg)
		return
	}
	if msg := passwordProblem(req.Password); msg != "" {
		writeError(w, http.StatusBadRequest, "bad_password", msg)
		return
	}
	secret, ok := a.checkNewTOTP(w, req.TOTPSecret, req.Code)
	if !ok {
		return
	}
	err := a.Store.CreateAdminAccount(store.AdminAccount{Username: username,
		PasswordHash: auth.HashPassword(req.Password), TOTPSecret: secret})
	if errors.Is(err, store.ErrExists) {
		writeError(w, http.StatusConflict, "already_set_up", "The admin account already exists. Log in instead.")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := a.LoadAccount(); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Guard.AdminLogin.Reset(clientIP(r).String())
	if !a.startAdminSession(w, r) {
		return
	}
	a.adminDid(r, "set up the admin account "+username+map[bool]string{true: " with a second factor", false: ""}[secret != ""])
	writeJSON(w, http.StatusOK, map[string]any{"username": username, "totp": secret != ""})
}

// cleanUsername trims the name and checks it; msg is the problem, if any.
func cleanUsername(s string) (name, msg string) {
	name = strings.TrimSpace(s)
	switch {
	case name == "":
		return "", "Choose a username."
	case utf8.RuneCountInString(name) > adminUsernameMax:
		return "", "The username is too long (at most 40 characters)."
	case strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }):
		return "", "The username has characters that aren't allowed."
	}
	return name, ""
}

func passwordProblem(pw string) string {
	switch {
	case utf8.RuneCountInString(pw) < adminPasswordMin:
		return "The password needs at least 12 characters."
	case len(pw) > maxPasswordLen:
		return "The password is too long."
	}
	return ""
}

// checkNewTOTP accepts an empty secret (no second factor) or a valid secret with a current code.
func (a *App) checkNewTOTP(w http.ResponseWriter, secret, code string) (string, bool) {
	secret = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	if secret == "" {
		return "", true
	}
	if _, err := auth.TOTPCode(secret, a.Now()); err != nil || len(secret) < 16 || len(secret) > 128 {
		writeError(w, http.StatusBadRequest, "bad_totp", "That two-factor secret isn't valid.")
		return "", false
	}
	if !auth.CheckTOTP(secret, code, a.Now()) {
		writeError(w, http.StatusBadRequest, "bad_code", "That code doesn't match. Check the time on your phone and try the next code.")
		return "", false
	}
	return secret, true
}

// --- the admin's own account ---

// checkAdminPassword answers and returns false unless pw is the admin's password (wrong tries count
// against RATE_ADMIN_LOGIN).
func (a *App) checkAdminPassword(w http.ResponseWriter, r *http.Request, pw string) bool {
	ip := clientIP(r)
	if !a.Guard.AdminLogin.Check(ip.String(), 1) && !a.Guard.Exempt(ip) {
		tooMany(w, a.Guard.AdminLogin.RetryAfter(ip.String()))
		return false
	}
	if !auth.VerifyPassword(a.account().PasswordHash, pw) {
		a.Guard.Allow(a.Guard.AdminLogin, ip, "admin logins", 1)
		writeError(w, http.StatusForbidden, "wrong_password", "Your current password is wrong.")
		return false
	}
	return true
}

func (a *App) accountPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !readJSON(w, r, &req, 8<<10) || !a.checkAdminPassword(w, r, req.Current) {
		return
	}
	if msg := passwordProblem(req.New); msg != "" {
		writeError(w, http.StatusBadRequest, "bad_password", msg)
		return
	}
	keep := a.adminSession(r).TokenHash
	if err := a.Store.SetAdminPassword(auth.HashPassword(req.New), keep); err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := a.LoadAccount(); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.adminDid(r, "changed the admin password (other admin sessions logged out)")
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) accountNewTOTP(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, newTOTP(a.account().Username))
}

// accountSetTOTP turns the second factor on, replaces it, or (secret "") turns it off.
func (a *App) accountSetTOTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Secret   string `json:"secret"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &req, 8<<10) || !a.checkAdminPassword(w, r, req.Password) {
		return
	}
	secret, ok := a.checkNewTOTP(w, req.Secret, req.Code)
	if !ok {
		return
	}
	if err := a.Store.SetAdminTOTP(secret); err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := a.LoadAccount(); err != nil {
		a.serverError(w, r, err)
		return
	}
	if secret == "" {
		a.adminDid(r, "turned off the admin's second factor")
	} else {
		a.adminDid(r, "set up a new second factor for the admin")
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Settings page ---

func (a *App) settingsList(w http.ResponseWriter, r *http.Request) ([]config.Setting, bool) {
	saved, err := a.Store.Settings()
	if err != nil {
		a.serverError(w, r, err)
		return nil, false
	}
	return a.cfg().Settings(saved), true
}

func (a *App) adminSettings(w http.ResponseWriter, r *http.Request) {
	list, ok := a.settingsList(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": list})
}

// adminSaveSettings takes {"values": {NAME: "value"}} for page settings; "" (or the default)
// goes back to the default. Everything is checked together and applied at once, or nothing is.
func (a *App) adminSaveSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Values map[string]string `json:"values"`
	}
	if !readJSON(w, r, &req, 64<<10) {
		return
	}
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	saved, err := a.Store.Settings()
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	defaults := map[string]string{}
	for _, s := range config.Defaults().Settings(nil) {
		defaults[s.Name] = s.Default
	}
	next := map[string]string{}
	for k, v := range saved {
		next[k] = v
	}
	var changed []string
	for name, v := range req.Values {
		if !config.IsPage(name) {
			writeError(w, http.StatusBadRequest, "not_editable", name+" isn't a setting that can be changed here.")
			return
		}
		v = strings.TrimSpace(v)
		if len(v) > 4000 {
			writeError(w, http.StatusBadRequest, "too_long", name+" is too long.")
			return
		}
		old, had := next[name]
		if v == "" || v == defaults[name] {
			delete(next, name)
			if had {
				changed = append(changed, name)
			}
		} else if !had || old != v {
			next[name] = v
			changed = append(changed, name)
		}
	}
	env := a.Env
	if env == nil {
		env = func(string) string { return "" }
	}
	cfg, err := config.Load(config.Lookup(env, next))
	var bad config.Errors
	if errors.As(err, &bad) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid", "message": "Some values aren't valid.",
			"fields": bad.Map()})
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if err := a.Store.ReplaceSettings(next); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Apply(cfg)
	if len(changed) > 0 {
		slices.Sort(changed)
		a.adminDid(r, "changed settings: "+strings.Join(changed, ", "))
	}
	list, ok := a.settingsList(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": list, "changed": changed})
}
