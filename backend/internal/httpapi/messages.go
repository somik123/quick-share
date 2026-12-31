package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/live"
	"github.com/somik123/quick-share/backend/internal/store"
)

const (
	maxFilesPerMessage = 20
	defaultPageSize    = 50
	maxPageSize        = 200
)

var (
	deviceIDRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	base64ishRE = regexp.MustCompile(`^[A-Za-z0-9+/=\s]+$`)
	fileIDRE    = regexp.MustCompile(`^[A-Za-z0-9_-]{10,40}$`)
)

type messagesResponse struct {
	Messages []store.Message `json:"messages"`
	More     bool            `json:"more"`
	LatestID int64           `json:"latest_id"`
}

func queryInt(r *http.Request, key string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return max(n, 0)
}

func (a *App) listMessages(w http.ResponseWriter, r *http.Request) {
	t := a.requireAccess(w, r)
	if t == nil {
		return
	}
	page := store.MessagePage{After: queryInt(r, "after"), Before: queryInt(r, "before"), Limit: int(queryInt(r, "limit"))}
	if page.Limit <= 0 {
		page.Limit = defaultPageSize
	}
	page.Limit = min(page.Limit, maxPageSize)

	etag := fmt.Sprintf(`W/"%d-%d-%d-%d"`, t.Version, page.After, page.Before, page.Limit)
	if r.Header.Get("If-None-Match") == etag {
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	list, more, err := a.Store.ListMessages(t.ID, page)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	latest, err := a.Store.LatestMessageID(t.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if list == nil {
		list = []store.Message{}
	}
	for i := range list {
		list[i].IP = "" // only the admin sees IPs
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	writeJSON(w, http.StatusOK, messagesResponse{Messages: list, More: more, LatestID: latest})
}

type postMessageRequest struct {
	Body          string   `json:"body"`
	Encrypted     bool     `json:"encrypted"`
	AuthorName    string   `json:"author_name"`
	ExpiryMinutes int      `json:"expiry_minutes"`
	FileIDs       []string `json:"file_ids"`
	DeviceID      string   `json:"device_id"`
}

type postMessageResponse struct {
	Message     store.Message `json:"message"`
	DeleteToken string        `json:"delete_token"`
}

// cleanName trims a display name and drops control and invisible formatting characters.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func (a *App) postMessage(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	var req postMessageRequest
	// The body limit allows for the longest message in 4-byte characters, plus the envelope.
	if !readJSON(w, r, &req, int64(a.cfg().MessageMaxChars)*4+64<<10) {
		return
	}
	t := a.requireAccess(w, r)
	if t == nil {
		return
	}

	body := strings.TrimRight(req.Body, " \t\r\n")
	if !utf8.ValidString(body) {
		writeError(w, http.StatusBadRequest, "bad_body", "Message isn't valid text.")
		return
	}
	if strings.TrimSpace(body) == "" && len(req.FileIDs) == 0 {
		writeError(w, http.StatusBadRequest, "empty", "Write something or attach a file.")
		return
	}
	if utf8.RuneCountInString(body) > a.cfg().MessageMaxChars {
		writeError(w, http.StatusBadRequest, "too_long",
			"Message is too long (most "+itoa(a.cfg().MessageMaxChars)+" characters).")
		return
	}
	if req.Encrypted && !base64ishRE.MatchString(body) {
		writeError(w, http.StatusBadRequest, "bad_body", "Encrypted message isn't in the expected format.")
		return
	}
	name := cleanName(req.AuthorName)
	if name == "" {
		name = "Anonymous"
	}
	if utf8.RuneCountInString(name) > a.cfg().AuthorNameMax {
		writeError(w, http.StatusBadRequest, "bad_name", "Name is too long (most "+itoa(a.cfg().AuthorNameMax)+" characters).")
		return
	}
	if word := a.bannedWord(name); word != "" && !a.isAdmin(r) {
		writeError(w, http.StatusBadRequest, "bad_name", "Names can't contain \""+word+"\".")
		return
	}
	if !slices.Contains(a.cfg().ExpiryChoices, req.ExpiryMinutes) {
		writeError(w, http.StatusBadRequest, "bad_expiry", "Pick one of the offered expiry times.")
		return
	}
	if len(req.FileIDs) > maxFilesPerMessage {
		writeError(w, http.StatusBadRequest, "too_many_files", "At most "+itoa(maxFilesPerMessage)+" files per message.")
		return
	}
	seen := map[string]bool{}
	for _, id := range req.FileIDs {
		if !fileIDRE.MatchString(id) || seen[id] {
			writeError(w, http.StatusBadRequest, "bad_file", "Bad file id.")
			return
		}
		seen[id] = true
	}
	device := req.DeviceID
	if !deviceIDRE.MatchString(device) {
		device = ""
	}
	if !a.Guard.Allow(a.Guard.Post, ip, "messages", 1) {
		tooMany(w, a.Guard.Post.RetryAfter(ip.String()))
		return
	}

	now := a.Now()
	token := auth.RandomID(24)
	m := &store.Message{
		TopicID: t.ID, Body: body, Encrypted: req.Encrypted, AuthorName: name,
		CreatedAt: now.Unix(),
		ExpiresAt: now.Add(time.Duration(req.ExpiryMinutes) * time.Minute).Unix(), IP: ip.String(),
	}
	if device != "" {
		m.AvatarSeed = a.Signer.AvatarSeed(name, "device|"+device)
	} else { // without a device id the avatar follows the name and IP
		m.AvatarSeed = a.Signer.AvatarSeed(name, "ip|"+ip.String())
	}
	err := a.Store.CreateMessage(m, auth.SHA256Hex(token), req.FileIDs)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "bad_file", "An attached file is missing or already used. Upload it again.")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Hub.Publish(t.ID, live.Event{Type: "new", ID: m.ID})
	a.Log.Info("message posted", "topic", t.Name, "id", m.ID, "encrypted", m.Encrypted, "files", len(m.Files),
		"ip", ip.String())
	m.IP = ""
	writeJSON(w, http.StatusCreated, postMessageResponse{Message: *m, DeleteToken: token})
}

// deleteMessage: allowed with the message's delete token; in a password-protected topic for anyone
// who has access; and always for the admin.
func (a *App) deleteMessage(w http.ResponseWriter, r *http.Request) {
	t := a.requireAccess(w, r)
	if t == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No such message.")
		return
	}
	_, hash, err := a.Store.GetMessage(t.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "No such message.")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	token := r.Header.Get("X-Delete-Token")
	allowed := t.Protected() || a.isAdmin(r) || (token != "" && auth.EqualStrings(auth.SHA256Hex(token), hash))
	if !allowed {
		writeError(w, http.StatusForbidden, "not_yours", "Only the person who posted this (or the admin) can delete it.")
		return
	}
	if _, err := a.Store.DeleteMessages([]int64{id}); err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Hub.Publish(t.ID, live.Event{Type: "deleted", IDs: []int64{id}})
	a.Log.Info("message deleted", "topic", t.Name, "id", id, "ip", clientIP(r).String())
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) events(w http.ResponseWriter, r *http.Request) {
	t := a.requireAccess(w, r)
	if t == nil {
		return
	}
	latest, err := a.Store.LatestMessageID(t.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.Hub.Serve(w, r, t.ID, clientIP(r), latest)
}
