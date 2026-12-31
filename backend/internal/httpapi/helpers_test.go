package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/cleanup"
	"github.com/somik123/quick-share/backend/internal/config"
	"github.com/somik123/quick-share/backend/internal/db"
	"github.com/somik123/quick-share/backend/internal/guard"
	"github.com/somik123/quick-share/backend/internal/live"
	"github.com/somik123/quick-share/backend/internal/store"
)

type testEnv struct {
	t       *testing.T
	app     *App
	srv     *httptest.Server
	now     time.Time
	cleaner *cleanup.Cleaner
}

// newEnv starts the app on a test server. The test client connects from 127.0.0.1, which is a
// trusted proxy by default, so tests pick the visitor's IP with X-Forwarded-For.
func newEnv(t *testing.T, extra map[string]string) *testEnv {
	t.Helper()
	dir := t.TempDir()
	vars := map[string]string{
		"DEV_ENV": "true", "DB_DIR": filepath.Join(dir, "db"), "FILES_DIR": filepath.Join(dir, "files"),
		"LOG_DIR": filepath.Join(dir, "logs"), "IMAGE_MAX_PX": "100",
	}
	for k, v := range extra {
		vars[k] = v
	}
	cfg, err := config.Load(func(k string) string { return vars[k] })
	if err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{t: t, now: time.Unix(1_800_000_000, 0)}
	clock := func() time.Time { return e.now }
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	liveCfg := config.NewLive(cfg)
	g, err := guard.New(liveCfg, database, log, clock)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(database, cfg.FilesDir, clock)
	hub := live.NewHub(time.Second, cfg.SSEMaxPerIP)
	e.app = &App{Cfg: liveCfg, Env: func(k string) string { return vars[k] }, Store: st, Guard: g, Hub: hub, Signer: auth.NewSigner([]byte("test-secret-test-secret-test-sec")),
		Log: log, Now: clock, DiskFree: func(string) int64 { return -1 }}
	e.cleaner = &cleanup.Cleaner{Cfg: liveCfg, Store: st, Guard: g, Hub: hub, Log: log, Now: clock}
	if err := e.app.LoadAccount(); err != nil {
		t.Fatal(err)
	}
	e.srv = httptest.NewServer(e.app.Handler())
	t.Cleanup(func() {
		hub.CloseAll()
		e.srv.Close()
		database.Close()
	})
	return e
}

type client struct {
	e    *testEnv
	http *http.Client
	ip   string
}

func (e *testEnv) client(ip string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar}, ip: ip}
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("not JSON (%d): %s", r.status, r.body)
	}
	return m
}

func (c *client) request(method, path string, body io.Reader, hdr map[string]string) resp {
	c.e.t.Helper()
	req, err := http.NewRequest(method, c.e.srv.URL+path, body)
	if err != nil {
		c.e.t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", c.ip)
	if method != http.MethodGet {
		req.Header.Set("X-Requested-With", "quick-share")
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, header: res.Header, body: b}
}

func (c *client) send(method, path string, v any, hdr ...map[string]string) resp {
	c.e.t.Helper()
	var body io.Reader
	h := map[string]string{}
	if v != nil {
		b, _ := json.Marshal(v)
		body = bytes.NewReader(b)
		h["Content-Type"] = "application/json"
	}
	for _, m := range hdr {
		for k, val := range m {
			h[k] = val
		}
	}
	return c.request(method, path, body, h)
}

func (c *client) get(path string) resp { return c.send(http.MethodGet, path, nil) }

func (c *client) upload(topic, kind, name string, data []byte, extra map[string]string) resp {
	c.e.t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("kind", kind)
	for k, v := range extra {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	return c.request(http.MethodPost, "/api/topics/"+topic+"/files", &b, map[string]string{"Content-Type": mw.FormDataContentType()})
}

func (c *client) post(topic, body string, extra map[string]any) resp {
	c.e.t.Helper()
	m := map[string]any{"body": body, "expiry_minutes": 60, "author_name": "Tester", "device_id": "device-12345"}
	for k, v := range extra {
		m[k] = v
	}
	return c.send(http.MethodPost, "/api/topics/"+topic+"/messages", m)
}

func expect(t *testing.T, r resp, status int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
}

// addAdmin creates the admin account directly in the store (as the setup page would).
func (e *testEnv) addAdmin(username, password, totpSecret string) {
	e.t.Helper()
	if err := e.app.Store.CreateAdminAccount(store.AdminAccount{Username: username,
		PasswordHash: auth.HashPassword(password), TOTPSecret: totpSecret}); err != nil {
		e.t.Fatal(err)
	}
	if err := e.app.LoadAccount(); err != nil {
		e.t.Fatal(err)
	}
}
