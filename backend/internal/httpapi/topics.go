package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/store"
)

const (
	topicCookie    = "qs_t"
	maxPasswordLen = 256
)

var topicNameRE = regexp.MustCompile(`^[a-z0-9_-]+$`)

// normalizeTopicName lower-cases and checks a topic name; it returns a message for the user when
// the name isn't allowed.
func (a *App) normalizeTopicName(name string) (string, string) {
	name = strings.ToLower(strings.TrimSpace(name))
	n := utf8.RuneCountInString(name)
	if n < a.cfg().TopicNameMin || n > a.cfg().TopicNameMax {
		return "", "Topic names are " + itoa(a.cfg().TopicNameMin) + " to " + itoa(a.cfg().TopicNameMax) + " characters long."
	}
	if !topicNameRE.MatchString(name) {
		return "", "Topic names may use only letters, numbers, - and _."
	}
	if w := a.bannedWord(name); w != "" {
		return "", "Topic names can't contain \"" + w + "\"."
	}
	return name, ""
}

func (a *App) bannedWord(s string) string {
	s = strings.ToLower(s)
	for _, w := range a.cfg().BannedWords {
		if strings.Contains(s, w) {
			return w
		}
	}
	return ""
}

// topicFromPath loads the topic named in the URL; it writes the error response itself.
func (a *App) topicFromPath(w http.ResponseWriter, r *http.Request) *store.Topic {
	name := strings.ToLower(r.PathValue("name"))
	if !topicNameRE.MatchString(name) || len(name) > 64 {
		writeError(w, http.StatusNotFound, "not_found", "No topic with that name.")
		return nil
	}
	t, err := a.Store.GetTopic(name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "No topic with that name.")
		return nil
	}
	if err != nil {
		a.serverError(w, r, err)
		return nil
	}
	return t
}

// hasAccess: the browser holds a valid access cookie for this topic (with the current password
// version), or is the logged-in admin.
func (a *App) hasAccess(r *http.Request, t *store.Topic) bool {
	if c, err := r.Cookie(topicCookie); err == nil {
		f, err := a.Signer.Verify("topic", c.Value, a.Now())
		if err == nil && len(f) == 2 && f[0] == strconv.FormatInt(t.ID, 10) &&
			f[1] == strconv.FormatInt(t.PasswordVersion, 10) {
			return true
		}
	}
	return a.isAdmin(r)
}

// requireAccess loads the topic and checks access; it writes the error response itself.
func (a *App) requireAccess(w http.ResponseWriter, r *http.Request) *store.Topic {
	t := a.topicFromPath(w, r)
	if t == nil {
		return nil
	}
	if !a.hasAccess(r, t) {
		writeError(w, http.StatusForbidden, "no_access", "Open the topic first (it may need its password).")
		return nil
	}
	return t
}

func (a *App) topicCookiePath(name string) string { return "/api/topics/" + name + "/" }

func (a *App) setTopicCookie(w http.ResponseWriter, t *store.Topic) {
	maxAge := time.Duration(a.cfg().TopicAccessDays) * 24 * time.Hour
	val := a.Signer.Sign("topic", a.Now().Add(maxAge), strconv.FormatInt(t.ID, 10), strconv.FormatInt(t.PasswordVersion, 10))
	http.SetCookie(w, &http.Cookie{
		Name: topicCookie, Value: val, Path: a.topicCookiePath(t.Name), MaxAge: int(maxAge.Seconds()),
		HttpOnly: true, Secure: !a.cfg().DevEnv, SameSite: http.SameSiteStrictMode,
	})
}

type topicInfoResponse struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	HasAccess bool   `json:"has_access"`
}

func (a *App) getConfig(w http.ResponseWriter, r *http.Request) {
	c := a.cfg()
	writeJSON(w, http.StatusOK, map[string]any{
		"topic_name_min":         c.TopicNameMin,
		"topic_name_max":         c.TopicNameMax,
		"require_topic_password": c.RequireTopicPassword,
		"allow_topic_create":     c.AllowTopicCreate,
		"message_max_chars":      c.MessageMaxChars,
		"author_name_max":        c.AuthorNameMax,
		"expiry_choices":         c.ExpiryChoices,
		"expiry_default":         c.ExpiryDefault,
		"max_file_mb":            c.MaxFileMB,
		"max_files_per_message":  maxFilesPerMessage,
		"image_resize":           c.ImageResize,
		"image_max_px":           c.ImageMaxPx,
		"image_jpeg_quality":     c.ImageJPEGQuality,
		"pbkdf2_iterations":      c.EncryptionPBKDF2Iterations,
		"poll_fallback_seconds":  c.PollFallbackSeconds,
		"admin_enabled":          a.account() != nil,
	})
}

type createTopicRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (a *App) createTopic(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	admin := a.isAdmin(r)
	if !a.cfg().AllowTopicCreate && !admin {
		writeError(w, http.StatusForbidden, "create_disabled", "Only the admin can create topics here.")
		return
	}
	var req createTopicRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	name, msg := a.normalizeTopicName(req.Name)
	if msg != "" {
		writeError(w, http.StatusBadRequest, "bad_name", msg)
		return
	}
	if a.cfg().RequireTopicPassword && req.Password == "" {
		writeError(w, http.StatusBadRequest, "password_required", "New topics need a password.")
		return
	}
	if len(req.Password) > maxPasswordLen {
		writeError(w, http.StatusBadRequest, "bad_password", "Password is too long.")
		return
	}
	if !admin && !a.Guard.Allow(a.Guard.Create, ip, "topic creation", 1) {
		tooMany(w, a.Guard.Create.RetryAfter(ip.String()))
		return
	}
	hash := ""
	if req.Password != "" {
		hash = auth.HashPassword(req.Password)
	}
	t, err := a.Store.CreateTopic(name, hash, ip.String())
	if errors.Is(err, store.ErrExists) {
		writeError(w, http.StatusConflict, "exists", "That topic already exists. Open it instead.")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Log.Info("topic created", "topic", name, "protected", hash != "", "ip", ip.String())
	a.setTopicCookie(w, t)
	writeJSON(w, http.StatusCreated, topicInfoResponse{Name: t.Name, Protected: t.Protected(), HasAccess: true})
}

func (a *App) topicInfo(w http.ResponseWriter, r *http.Request) {
	t := a.topicFromPath(w, r)
	if t == nil {
		return
	}
	writeJSON(w, http.StatusOK, topicInfoResponse{Name: t.Name, Protected: t.Protected(), HasAccess: a.hasAccess(r, t)})
}

type openTopicRequest struct {
	Password string `json:"password"`
}

func (a *App) openTopic(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	var req openTopicRequest
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	t := a.topicFromPath(w, r)
	if t == nil {
		return
	}
	if t.Protected() && !a.isAdmin(r) {
		if a.Guard.TopicLoginPaused(t.Name) {
			writeError(w, http.StatusTooManyRequests, "topic_paused",
				"Too many wrong passwords for this topic. Try again in 15 minutes.")
			return
		}
		if !a.Guard.Exempt(ip) && !a.Guard.OpenIP.Check(ip.String(), 1) {
			tooMany(w, a.Guard.OpenIP.RetryAfter(ip.String()))
			return
		}
		if len(req.Password) > maxPasswordLen || !auth.VerifyPassword(t.PasswordHash, req.Password) {
			a.Guard.WrongTopicPassword(ip, t.Name)
			writeError(w, http.StatusForbidden, "wrong_password", "Wrong password.")
			return
		}
	}
	a.setTopicCookie(w, t)
	a.Store.TouchTopic(t.ID)
	writeJSON(w, http.StatusOK, topicInfoResponse{Name: t.Name, Protected: t.Protected(), HasAccess: true})
}

func (a *App) closeTopic(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(r.PathValue("name"))
	if !topicNameRE.MatchString(name) {
		writeError(w, http.StatusNotFound, "not_found", "No topic with that name.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: topicCookie, Value: "", Path: a.topicCookiePath(name), MaxAge: -1,
		HttpOnly: true, Secure: !a.cfg().DevEnv, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}
