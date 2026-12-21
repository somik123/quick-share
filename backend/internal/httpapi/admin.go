package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/live"
	"github.com/somik123/quick-share/backend/internal/logs"
	"github.com/somik123/quick-share/backend/internal/store"
)

const adminCookie = "qs_admin"

func (a *App) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/admin/login", a.adminLogin)
	mux.HandleFunc("POST /api/admin/logout", a.adminLogout)
	mux.HandleFunc("GET /api/admin/me", a.admin(a.adminMe))
	mux.HandleFunc("GET /api/admin/overview", a.admin(a.adminOverview))
	mux.HandleFunc("GET /api/admin/topics", a.admin(a.adminTopics))
	mux.HandleFunc("GET /api/admin/topics/{name}", a.admin(a.adminTopic))
	mux.HandleFunc("PUT /api/admin/topics/{name}/password", a.admin(a.adminTopicPassword))
	mux.HandleFunc("DELETE /api/admin/topics/{name}", a.admin(a.adminDeleteTopic))
	mux.HandleFunc("DELETE /api/admin/messages/{id}", a.admin(a.adminDeleteMessage))
	mux.HandleFunc("GET /api/admin/files", a.admin(a.adminFiles))
	mux.HandleFunc("DELETE /api/admin/files/{id}", a.admin(a.adminDeleteFile))
	mux.HandleFunc("GET /api/admin/blocks", a.admin(a.adminBlocks))
	mux.HandleFunc("POST /api/admin/blocks", a.admin(a.adminAddBlock))
	mux.HandleFunc("DELETE /api/admin/blocks/{id}", a.admin(a.adminRemoveBlock))
	mux.HandleFunc("GET /api/admin/allowlist", a.admin(a.adminAllowlist))
	mux.HandleFunc("POST /api/admin/allowlist", a.admin(a.adminAddAllow))
	mux.HandleFunc("DELETE /api/admin/allowlist/{id}", a.admin(a.adminRemoveAllow))
	mux.HandleFunc("GET /api/admin/activity", a.admin(a.adminActivity))
	mux.HandleFunc("GET /api/admin/logs", a.admin(a.adminLogs))
	mux.HandleFunc("GET /api/admin/logs/download", a.admin(a.adminLogDownload))
	mux.HandleFunc("GET /api/admin/settings", a.admin(a.adminSettings))
}

// adminSession returns the logged-in admin's session (nil when not logged in), sliding its expiry.
func (a *App) adminSession(r *http.Request) *store.AdminSession {
	if !a.Cfg.AdminEnabled() {
		return nil
	}
	c, err := r.Cookie(adminCookie)
	if err != nil || len(c.Value) < 20 || len(c.Value) > 100 {
		return nil
	}
	s, err := a.Store.GetAdminSession(auth.SHA256Hex(c.Value))
	if err != nil {
		return nil
	}
	now := a.Now().Unix()
	if now-s.LastSeenAt >= 60 {
		a.Store.ExtendAdminSession(s.TokenHash, now, now+int64(a.Cfg.AdminSessionHours)*3600)
	}
	return s
}

func (a *App) isAdmin(r *http.Request) bool { return a.adminSession(r) != nil }

func (a *App) admin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Cfg.AdminEnabled() {
			writeError(w, http.StatusNotFound, "admin_off", "The admin account isn't set up (ADMIN_USERNAME, ADMIN_PASSWORD).")
			return
		}
		if !a.isAdmin(r) {
			writeError(w, http.StatusUnauthorized, "login", "Log in as admin first.")
			return
		}
		h(w, r)
	}
}

func (a *App) adminDid(r *http.Request, what string) {
	a.Guard.Activity("admin", clientIP(r).String(), what)
	a.Log.Info("admin action", "what", what, "ip", clientIP(r).String())
}

type adminLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (a *App) adminLogin(w http.ResponseWriter, r *http.Request) {
	if !a.Cfg.AdminEnabled() {
		writeError(w, http.StatusNotFound, "admin_off", "The admin account isn't set up.")
		return
	}
	ip := clientIP(r)
	var req adminLoginRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	if !a.Guard.Allow(a.Guard.AdminLogin, ip, "admin logins", 1) {
		tooMany(w, a.Guard.AdminLogin.RetryAfter(ip.String()))
		return
	}
	userOK := auth.EqualStrings(req.Username, a.Cfg.AdminUsername)
	var passOK bool
	if auth.IsHash(a.Cfg.AdminPassword) {
		passOK = auth.VerifyPassword(a.Cfg.AdminPassword, req.Password)
	} else {
		passOK = auth.EqualStrings(req.Password, a.Cfg.AdminPassword)
	}
	codeOK := a.Cfg.AdminTOTPSecret == "" || auth.CheckTOTP(a.Cfg.AdminTOTPSecret, req.Code, a.Now())
	if !userOK || !passOK || !codeOK {
		a.Guard.Activity("admin_login_failed", ip.String(), "user "+strconv.Quote(truncate(req.Username, 40)))
		a.Log.Warn("admin login failed", "ip", ip.String())
		writeError(w, http.StatusUnauthorized, "bad_login", "Wrong username, password or code.")
		return
	}
	a.Guard.AdminLogin.Reset(ip.String())
	token := auth.RandomID(32)
	now := a.Now().Unix()
	if err := a.Store.CreateAdminSession(store.AdminSession{
		TokenHash: auth.SHA256Hex(token), CreatedAt: now, LastSeenAt: now,
		ExpiresAt: now + int64(a.Cfg.AdminSessionHours)*3600, IP: ip.String(),
		UserAgent: truncate(r.UserAgent(), 300),
	}); err != nil {
		a.serverError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: token, Path: "/", HttpOnly: true, Secure: !a.Cfg.DevEnv,
		SameSite: http.SameSiteStrictMode, MaxAge: 30 * 24 * 3600}) // the server-side expiry is what counts
	a.adminDid(r, "logged in")
	writeJSON(w, http.StatusOK, map[string]any{"username": a.Cfg.AdminUsername})
}

func (a *App) adminLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(adminCookie); err == nil {
		a.Store.DeleteAdminSession(auth.SHA256Hex(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: !a.Cfg.DevEnv, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (a *App) adminMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"username": a.Cfg.AdminUsername, "totp": a.Cfg.AdminTOTPSecret != ""})
}

func (a *App) adminOverview(w http.ResponseWriter, r *http.Request) {
	st, err := a.Store.Stats()
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	var free int64 = -1
	if a.DiskFree != nil {
		free = a.DiskFree(a.Cfg.FilesDir)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":            st,
		"storage_max_mb":   a.Cfg.StorageMaxMB,
		"topic_max_mb":     a.Cfg.TopicMaxMB,
		"disk_free_bytes":  free,
		"min_free_disk_mb": a.Cfg.MinFreeDiskMB,
		"live_connections": a.Hub.Count(),
		"geo_filter":       a.Guard.Geo.Enabled(),
		"auto_block":       a.Cfg.AutoBlock,
	})
}

func pageArgs(r *http.Request) (limit, offset int) {
	limit = int(queryInt(r, "limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return limit, int(queryInt(r, "offset"))
}

func (a *App) adminTopics(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageArgs(r)
	q := r.URL.Query()
	list, total, err := a.Store.ListTopics(store.TopicFilter{Show: q.Get("show"), Sort: q.Get("sort"),
		Query: truncate(q.Get("q"), 64), Limit: limit, Offset: offset})
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	type row struct {
		store.Topic
		Protected bool `json:"protected"`
	}
	out := make([]row, 0, len(list))
	for _, t := range list {
		out = append(out, row{Topic: t, Protected: t.Protected()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"topics": out, "total": total})
}

func (a *App) adminTopic(w http.ResponseWriter, r *http.Request) {
	t := a.topicFromPath(w, r)
	if t == nil {
		return
	}
	msgs, err := a.Store.ListAllMessages(t.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"topic": t, "protected": t.Protected(), "messages": msgs})
}

type passwordRequest struct {
	Password string `json:"password"`
}

func (a *App) adminTopicPassword(w http.ResponseWriter, r *http.Request) {
	var req passwordRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	t := a.topicFromPath(w, r)
	if t == nil {
		return
	}
	if len(req.Password) > maxPasswordLen {
		writeError(w, http.StatusBadRequest, "bad_password", "Password is too long.")
		return
	}
	if req.Password == "" && a.Cfg.RequireTopicPassword {
		writeError(w, http.StatusBadRequest, "password_required", "Topics need a password (REQUIRE_TOPIC_PASSWORD).")
		return
	}
	hash := ""
	if req.Password != "" {
		hash = auth.HashPassword(req.Password)
	}
	if err := a.Store.SetTopicPassword(t.ID, hash); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Hub.Publish(t.ID, live.Event{Type: "closed"}) // everyone has to open it again
	if hash == "" {
		a.adminDid(r, "removed the password of topic "+t.Name)
	} else {
		a.adminDid(r, "changed the password of topic "+t.Name)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminDeleteTopic(w http.ResponseWriter, r *http.Request) {
	t := a.topicFromPath(w, r)
	if t == nil {
		return
	}
	if err := a.Store.DeleteTopic(t.ID); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Hub.Publish(t.ID, live.Event{Type: "closed"})
	a.adminDid(r, "deleted topic "+t.Name)
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminDeleteMessage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No such message.")
		return
	}
	byTopic, err := a.Store.DeleteMessages([]int64{id})
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if len(byTopic) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "No such message.")
		return
	}
	for topic, ids := range byTopic {
		a.Hub.Publish(topic, live.Event{Type: "deleted", IDs: ids})
	}
	a.adminDid(r, "deleted message "+strconv.FormatInt(id, 10))
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminFiles(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageArgs(r)
	q := r.URL.Query()
	list, total, err := a.Store.ListFiles(store.FileFilter{Query: truncate(q.Get("q"), 100), Sort: q.Get("sort"),
		Limit: limit, Offset: offset})
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if list == nil {
		list = []store.AdminFile{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": list, "total": total})
}

func (a *App) adminDeleteFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	topics, err := a.Store.DeleteFiles([]string{id})
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if len(topics) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "No such file.")
		return
	}
	for _, t := range topics {
		a.Hub.Publish(t, live.Event{Type: "changed"})
	}
	a.adminDid(r, "deleted file "+id)
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminBlocks(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListBlocks()
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocks": list})
}

type blockRequest struct {
	CIDR    string `json:"cidr"`
	Reason  string `json:"reason"`
	Minutes int    `json:"minutes"`
}

func (a *App) adminAddBlock(w http.ResponseWriter, r *http.Request) {
	var req blockRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	reason := truncate(strings.TrimSpace(req.Reason), 200)
	if reason == "" {
		reason = "blocked by the admin"
	}
	if req.Minutes < 0 {
		writeError(w, http.StatusBadRequest, "bad_minutes", "Minutes can't be negative (0 = permanent).")
		return
	}
	if err := a.Guard.Block(req.CIDR, reason, req.Minutes); err != nil {
		writeError(w, http.StatusBadRequest, "bad_cidr", err.Error())
		return
	}
	a.adminDid(r, "blocked "+req.CIDR)
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminRemoveBlock(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No such block.")
		return
	}
	if err := a.Guard.Unblock(id); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.adminDid(r, "removed block "+strconv.FormatInt(id, 10))
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminAllowlist(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListAllowlist()
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	env := make([]string, 0, len(a.Cfg.IPAllowlist))
	for _, p := range a.Cfg.IPAllowlist {
		env = append(env, p.String())
	}
	writeJSON(w, http.StatusOK, map[string]any{"allowlist": list, "from_env": env})
}

type allowRequest struct {
	CIDR string `json:"cidr"`
	Note string `json:"note"`
}

func (a *App) adminAddAllow(w http.ResponseWriter, r *http.Request) {
	var req allowRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	if err := a.Guard.AllowlistAdd(req.CIDR, truncate(strings.TrimSpace(req.Note), 200)); err != nil {
		writeError(w, http.StatusBadRequest, "bad_cidr", err.Error())
		return
	}
	a.adminDid(r, "allowlisted "+req.CIDR)
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminRemoveAllow(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No such entry.")
		return
	}
	if err := a.Guard.AllowlistRemove(id); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.adminDid(r, "removed allowlist entry "+strconv.FormatInt(id, 10))
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) adminActivity(w http.ResponseWriter, r *http.Request) {
	limit := int(queryInt(r, "limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	list, err := a.Store.ListActivity(truncate(r.URL.Query().Get("kind"), 40), limit)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": list})
}

func (a *App) adminLogs(w http.ResponseWriter, r *http.Request) {
	days, err := logs.Days(a.Cfg.LogDir)
	if err != nil {
		days = nil
	}
	q := r.URL.Query()
	day := q.Get("day")
	if day == "" && len(days) > 0 {
		day = days[0]
	}
	var lines []string
	truncated := false
	if day != "" {
		lines, truncated, err = logs.Read(a.Cfg.LogDir, day, q.Get("level"), truncate(q.Get("q"), 200), 2000)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusBadRequest, "bad_day", "Can't read the log for that day.")
			return
		}
	}
	if lines == nil {
		lines = []string{}
	}
	if days == nil {
		days = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "day": day, "lines": lines, "truncated": truncated})
}

func (a *App) adminLogDownload(w http.ResponseWriter, r *http.Request) {
	day := r.URL.Query().Get("day")
	p := logs.Path(a.Cfg.LogDir, day)
	if p == "" {
		writeError(w, http.StatusBadRequest, "bad_day", "Give the day as YYYY-MM-DD.")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No log for that day.")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="quickshare-`+day+`.log"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (a *App) adminSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"settings": a.Cfg.Settings()})
}
