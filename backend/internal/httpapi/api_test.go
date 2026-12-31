package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestOpenTopicFlow(t *testing.T) {
	e := newEnv(t, nil)
	alice := e.client("198.51.100.1")
	bob := e.client("198.51.100.2")

	expect(t, alice.send("POST", "/api/topics", map[string]string{"name": "Notes"}), 201)
	expect(t, alice.send("POST", "/api/topics", map[string]string{"name": "notes"}), 409)

	r := alice.post("notes", "**hello** from the phone", nil)
	expect(t, r, 201)
	m := r.json(t)
	token := m["delete_token"].(string)
	msg := m["message"].(map[string]any)
	id := int(msg["id"].(float64))
	if msg["author_name"] != "Tester" || msg["ip"] != nil {
		t.Fatalf("bad message %v", msg)
	}

	r = alice.get("/api/topics/notes/messages")
	expect(t, r, 200)
	list := r.json(t)["messages"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["body"] != "**hello** from the phone" {
		t.Fatalf("list %v", list)
	}
	etag := r.header.Get("ETag")
	again := alice.request("GET", "/api/topics/notes/messages", nil, map[string]string{"If-None-Match": etag})
	expect(t, again, 304)

	// Bob has no access until he opens the topic (open topic: no password needed).
	expect(t, bob.get("/api/topics/notes/messages"), 403)
	expect(t, bob.send("POST", "/api/topics/notes/open", map[string]string{}), 200)
	expect(t, bob.get("/api/topics/notes/messages"), 200)

	// In an open topic only the poster (delete token) may delete.
	path := fmt.Sprintf("/api/topics/notes/messages/%d", id)
	expect(t, bob.send("DELETE", path, nil), 403)
	expect(t, bob.send("DELETE", path, nil, map[string]string{"X-Delete-Token": "wrong"}), 403)
	expect(t, bob.send("DELETE", path, nil, map[string]string{"X-Delete-Token": token}), 204)
	expect(t, alice.request("GET", "/api/topics/notes/messages", nil, map[string]string{"If-None-Match": etag}), 200)

	topic, _ := e.app.Store.GetTopic("notes")
	if topic.MessageCount != 0 || topic.EmptySince == nil {
		t.Fatalf("topic counters not updated: %+v", topic)
	}
}

func TestProtectedTopic(t *testing.T) {
	e := newEnv(t, nil)
	owner := e.client("198.51.100.1")
	other := e.client("198.51.100.2")
	expect(t, owner.send("POST", "/api/topics", map[string]string{"name": "secret", "password": "pw123"}), 201)
	id := int(owner.post("secret", "first", nil).json(t)["message"].(map[string]any)["id"].(float64))

	info := other.get("/api/topics/secret/info").json(t)
	if info["protected"] != true || info["has_access"] != false {
		t.Fatalf("info %v", info)
	}
	expect(t, other.send("POST", "/api/topics/secret/open", map[string]string{"password": "nope"}), 403)
	expect(t, other.get("/api/topics/secret/messages"), 403)
	expect(t, other.send("POST", "/api/topics/secret/open", map[string]string{"password": "pw123"}), 200)
	expect(t, other.get("/api/topics/secret/messages"), 200)
	// Protected topic: anyone with access may delete any message.
	expect(t, other.send("DELETE", fmt.Sprintf("/api/topics/secret/messages/%d", id), nil), 204)
	// Closing forgets the access.
	expect(t, other.send("POST", "/api/topics/secret/close", nil), 204)
	expect(t, other.get("/api/topics/secret/messages"), 403)
}

func TestAccessIsPerTopic(t *testing.T) {
	e := newEnv(t, nil)
	a := e.client("198.51.100.1")
	b := e.client("198.51.100.2")
	expect(t, a.send("POST", "/api/topics", map[string]string{"name": "abc", "password": "x"}), 201)
	expect(t, b.send("POST", "/api/topics", map[string]string{"name": "abcd", "password": "y"}), 201)
	expect(t, b.get("/api/topics/abcd/messages"), 200)
	expect(t, b.get("/api/topics/abc/messages"), 403) // "abcd" cookie must not open "abc"

	// A cookie copied from one topic doesn't work for another.
	tA, _ := e.app.Store.GetTopic("abc")
	tB, _ := e.app.Store.GetTopic("abcd")
	req, _ := http.NewRequest("GET", "/x", nil)
	req.AddCookie(&http.Cookie{Name: topicCookie, Value: e.app.Signer.Sign("topic", e.now.Add(time.Hour),
		fmt.Sprint(tB.ID), fmt.Sprint(tB.PasswordVersion))})
	if e.app.hasAccess(req, tA) {
		t.Fatal("cookie of another topic accepted")
	}
}

func TestPasswordChangeLogsEveryoneOut(t *testing.T) {
	e := newEnv(t, nil)
	a := e.client("198.51.100.1")
	expect(t, a.send("POST", "/api/topics", map[string]string{"name": "team", "password": "old"}), 201)
	topic, _ := e.app.Store.GetTopic("team")
	e.app.Store.SetTopicPassword(topic.ID, "")
	expect(t, a.get("/api/topics/team/messages"), 403)
}

func TestTopicNames(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.1")
	for _, name := range []string{"ab", "has space", "naïve", "myadminbox", strings.Repeat("x", 33), "../etc"} {
		expect(t, c.send("POST", "/api/topics", map[string]string{"name": name}), 400)
	}
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "Work-Code_1"}), 201)
	expect(t, c.get("/api/topics/work-code_1/info"), 200)
	expect(t, c.get("/api/topics/nothere/info"), 404)
}

func TestRequirePasswordAndCreateOff(t *testing.T) {
	e := newEnv(t, map[string]string{"REQUIRE_TOPIC_PASSWORD": "true"})
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "open1"}), 400)
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "open1", "password": "p"}), 201)

	e2 := newEnv(t, map[string]string{"ALLOW_TOPIC_CREATE": "false"})
	expect(t, e2.client("198.51.100.1").send("POST", "/api/topics", map[string]string{"name": "nope1"}), 403)
}

func TestCSRF(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.1")
	r := c.send("POST", "/api/topics", map[string]string{"name": "csrf1"}, map[string]string{"X-Requested-With": ""})
	expect(t, r, 403)
	r = c.send("POST", "/api/topics", map[string]string{"name": "csrf1"}, map[string]string{"Origin": "https://evil.example"})
	expect(t, r, 403)
	r = c.send("POST", "/api/topics", map[string]string{"name": "csrf1"}, map[string]string{"Origin": e.srv.URL})
	expect(t, r, 201)
	// Form posts (no JSON) are refused too.
	r = c.request("POST", "/api/topics", strings.NewReader("name=x"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	expect(t, r, 415)
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t, nil)
	r := e.client("198.51.100.1").get("/api/config")
	expect(t, r, 200)
	if !strings.Contains(r.header.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		r.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers %v", r.header)
	}
}

func TestMessageValidation(t *testing.T) {
	e := newEnv(t, map[string]string{"MESSAGE_MAX_CHARS": "10"})
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "val"}), 201)
	expect(t, c.post("val", "   ", nil), 400)
	expect(t, c.post("val", "12345678901", nil), 400)
	expect(t, c.post("val", "ok", map[string]any{"expiry_minutes": 7}), 400)
	expect(t, c.post("val", "ok", map[string]any{"author_name": "SiteAdmin"}), 400)
	expect(t, c.post("val", "<script>", map[string]any{"encrypted": true}), 400)
	expect(t, c.post("val", "ab+/c=", map[string]any{"encrypted": true}), 201)
	r := c.post("val", "héllo 👋", map[string]any{"author_name": "  A\u202eB  "})
	expect(t, r, 201)
	if name := r.json(t)["message"].(map[string]any)["author_name"]; name != "AB" {
		t.Fatalf("name not cleaned: %q", name)
	}
	expect(t, c.post("val", "x", map[string]any{"surprise": 1}), 400)
}

func TestWrongPasswordLimit(t *testing.T) {
	e := newEnv(t, map[string]string{"RATE_OPEN_PER_IP": "3/1h"})
	owner := e.client("198.51.100.1")
	attacker := e.client("203.0.113.9")
	expect(t, owner.send("POST", "/api/topics", map[string]string{"name": "vault", "password": "right"}), 201)
	for i := 0; i < 3; i++ {
		expect(t, attacker.send("POST", "/api/topics/vault/open", map[string]string{"password": "guess"}), 403)
	}
	expect(t, attacker.send("POST", "/api/topics/vault/open", map[string]string{"password": "right"}), 429)
	expect(t, owner.send("POST", "/api/topics/vault/open", map[string]string{"password": "right"}), 200)
}

func TestTopicLoginsPause(t *testing.T) {
	e := newEnv(t, map[string]string{"RATE_OPEN_PER_TOPIC": "2/1h"})
	expect(t, e.client("198.51.100.1").send("POST", "/api/topics", map[string]string{"name": "vault", "password": "right"}), 201)
	for i := 0; i < 3; i++ {
		e.client(fmt.Sprintf("203.0.113.%d", i+1)).send("POST", "/api/topics/vault/open", map[string]string{"password": "guess"})
	}
	r := e.client("198.51.100.5").send("POST", "/api/topics/vault/open", map[string]string{"password": "right"})
	expect(t, r, 429)
	e.now = e.now.Add(16 * time.Minute)
	expect(t, e.client("198.51.100.5").send("POST", "/api/topics/vault/open", map[string]string{"password": "right"}), 200)
}

func TestPostRateLimitAndAutoBlock(t *testing.T) {
	e := newEnv(t, map[string]string{"RATE_POST": "2/1h", "AUTO_BLOCK_STRIKES": "3"})
	c := e.client("203.0.113.50")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "spam"}), 201)
	expect(t, c.post("spam", "1", nil), 201)
	expect(t, c.post("spam", "2", nil), 201)
	r := c.post("spam", "3", nil)
	expect(t, r, 429)
	if r.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	c.post("spam", "4", nil)
	c.post("spam", "5", nil) // third strike → blocked
	r = c.get("/api/config")
	expect(t, r, 403)
	if r.json(t)["error"] != "blocked" {
		t.Fatal(string(r.body))
	}
	expect(t, e.client("198.51.100.1").get("/api/config"), 200)
}

func pngData(t *testing.T, w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.NRGBA{1, 2, 3, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestFiles(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "files"}), 201)

	// A plain file: stored as it is, always downloaded.
	r := c.upload("files", "file", "../../notes.txt", []byte("hello file"), nil)
	expect(t, r, 201)
	f := r.json(t)
	if f["name"] != "notes.txt" || f["mime"] != "text/plain" || f["is_image"] != false {
		t.Fatalf("file %v", f)
	}
	fileID := f["id"].(string)

	// A big picture: resized to IMAGE_MAX_PX (100) and shown inline.
	r = c.upload("files", "image", "photo.png", pngData(t, 400, 200), nil)
	expect(t, r, 201)
	img := r.json(t)
	if img["width"] != float64(100) || img["height"] != float64(50) || img["is_image"] != true {
		t.Fatalf("image %v", img)
	}
	imgID := img["id"].(string)

	// SVG is not accepted as a picture; as a file it's only ever downloaded.
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	expect(t, c.upload("files", "image", "x.svg", svg, nil), 400)
	r = c.upload("files", "file", "x.svg", svg, nil)
	expect(t, r, 201)
	svgID := r.json(t)["id"].(string)

	r = c.post("files", "see attached", map[string]any{"file_ids": []string{fileID, imgID, svgID}})
	expect(t, r, 201)
	if n := len(r.json(t)["message"].(map[string]any)["files"].([]any)); n != 3 {
		t.Fatalf("message has %d files", n)
	}
	// A file can be attached once only.
	expect(t, c.post("files", "again", map[string]any{"file_ids": []string{fileID}}), 409)

	r = c.get("/api/topics/files/files/" + fileID)
	expect(t, r, 200)
	if string(r.body) != "hello file" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "attachment") ||
		r.header.Get("Content-Type") != "application/octet-stream" ||
		!strings.Contains(r.header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download headers %v", r.header)
	}
	r = c.get("/api/topics/files/files/" + imgID)
	if r.header.Get("Content-Type") != "image/png" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "inline") {
		t.Fatalf("image headers %v", r.header)
	}
	r = c.get("/api/topics/files/files/" + svgID)
	if r.header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("svg served as %s", r.header.Get("Content-Type"))
	}

	// Other people need access to the topic.
	expect(t, e.client("198.51.100.2").get("/api/topics/files/files/"+fileID), 403)

	// Files of another topic can't be attached here.
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "other"}), 201)
	otherID := c.upload("other", "file", "o.txt", []byte("other"), nil).json(t)["id"].(string)
	expect(t, c.post("files", "steal", map[string]any{"file_ids": []string{otherID}}), 409)
}

func TestEncryptedUploadNeverInline(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "enc"}), 201)
	r := c.upload("enc", "image", "pic.png", []byte("ciphertext bytes"), map[string]string{"encrypted": "1", "image": "1"})
	expect(t, r, 201)
	id := r.json(t)["id"].(string)
	r = c.get("/api/topics/enc/files/" + id)
	if r.header.Get("Content-Type") != "application/octet-stream" {
		t.Fatal("encrypted file served inline")
	}
}

func TestUploadLimits(t *testing.T) {
	e := newEnv(t, map[string]string{"MAX_FILE_MB": "1", "TOPIC_MAX_MB": "2"})
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "big"}), 201)
	expect(t, c.upload("big", "file", "a.bin", bytes.Repeat([]byte("x"), 1<<20+10), nil), 413)
	expect(t, c.upload("big", "file", "b.bin", bytes.Repeat([]byte("x"), 900<<10), nil), 201)
	expect(t, c.upload("big", "file", "c.bin", bytes.Repeat([]byte("x"), 900<<10), nil), 201)
	expect(t, c.upload("big", "file", "d.bin", bytes.Repeat([]byte("x"), 900<<10), nil), 507)
	expect(t, c.upload("big", "file", "e.bin", nil, nil), 400)
}

func TestCleanupRemovesExpired(t *testing.T) {
	e := newEnv(t, map[string]string{"ORPHAN_FILE_MINUTES": "10"})
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "temp"}), 201)
	fileID := c.upload("temp", "file", "a.txt", []byte("bye"), nil).json(t)["id"].(string)
	orphanID := c.upload("temp", "file", "b.txt", []byte("never posted"), nil).json(t)["id"].(string)
	expect(t, c.post("temp", "short-lived", map[string]any{"expiry_minutes": 5, "file_ids": []string{fileID}}), 201)
	topic, _ := e.app.Store.GetTopic("temp")
	f, _ := e.app.Store.GetFile(topic.ID, fileID)
	path := e.app.Store.FilePath(f.StoredName)
	orphan, _ := e.app.Store.GetFile(topic.ID, orphanID)

	e.now = e.now.Add(6 * time.Minute)
	// Expired messages are hidden at once, before cleanup runs.
	if n := len(c.get("/api/topics/temp/messages").json(t)["messages"].([]any)); n != 0 {
		t.Fatalf("expired message still listed")
	}
	e.cleaner.RunOnce()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expired file still on disk")
	}
	if _, err := e.app.Store.GetFile(topic.ID, orphanID); err != nil {
		t.Fatal("orphan removed too early")
	}
	e.now = e.now.Add(5 * time.Minute)
	e.cleaner.RunOnce()
	if _, err := os.Stat(e.app.Store.FilePath(orphan.StoredName)); !os.IsNotExist(err) {
		t.Fatal("orphan upload not removed")
	}
	topic, _ = e.app.Store.GetTopic("temp")
	if topic.MessageCount != 0 || topic.BytesUsed != 0 || topic.EmptySince == nil {
		t.Fatalf("topic %+v", topic)
	}
}

func TestEmptyTopicsKeptByDefault(t *testing.T) {
	e := newEnv(t, nil)
	expect(t, e.client("198.51.100.1").send("POST", "/api/topics", map[string]string{"name": "lonely"}), 201)
	e.now = e.now.Add(1000 * 24 * time.Hour)
	e.cleaner.RunOnce()
	if _, err := e.app.Store.GetTopic("lonely"); err != nil {
		t.Fatal("empty topic deleted")
	}
	e2 := newEnv(t, map[string]string{"EMPTY_TOPIC_DELETE_DAYS": "30"})
	expect(t, e2.client("198.51.100.1").send("POST", "/api/topics", map[string]string{"name": "lonely"}), 201)
	e2.now = e2.now.Add(31 * 24 * time.Hour)
	e2.cleaner.RunOnce()
	if _, err := e2.app.Store.GetTopic("lonely"); err == nil {
		t.Fatal("empty topic kept despite EMPTY_TOPIC_DELETE_DAYS")
	}
}

func TestAdmin(t *testing.T) {
	e := newEnv(t, nil)
	e.addAdmin("boss", "s3cret-password!", "")
	user := e.client("198.51.100.1")
	admin := e.client("198.51.100.9")
	expect(t, user.send("POST", "/api/topics", map[string]string{"name": "private", "password": "pw"}), 201)
	expect(t, user.post("private", "hidden", nil), 201)
	expect(t, user.send("POST", "/api/topics", map[string]string{"name": "empty1"}), 201)

	expect(t, admin.get("/api/admin/overview"), 401)
	expect(t, admin.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "wrong"}), 401)
	expect(t, admin.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "s3cret-password!"}), 200)

	ov := admin.get("/api/admin/overview").json(t)
	if ov["stats"].(map[string]any)["topics"] != float64(2) {
		t.Fatalf("overview %v", ov)
	}
	empty := admin.get("/api/admin/topics?show=empty").json(t)
	if empty["total"] != float64(1) {
		t.Fatalf("empty topics %v", empty)
	}
	// The admin sees a protected topic without its password, with IPs.
	detail := admin.get("/api/admin/topics/private").json(t)
	if msgs := detail["messages"].([]any); len(msgs) != 1 || msgs[0].(map[string]any)["ip"] != "198.51.100.1" {
		t.Fatalf("detail %v", detail)
	}
	expect(t, admin.get("/api/topics/private/messages"), 200)

	expect(t, admin.send("PUT", "/api/admin/topics/private/password", map[string]string{"password": "new"}), 204)
	expect(t, user.get("/api/topics/private/messages"), 403) // logged out by the change

	expect(t, admin.send("POST", "/api/admin/blocks", map[string]any{"cidr": "203.0.113.0/24", "minutes": 0}), 204)
	expect(t, e.client("203.0.113.77").get("/api/config"), 403)
	blocks := admin.get("/api/admin/blocks").json(t)["blocks"].([]any)
	id := blocks[0].(map[string]any)["id"].(float64)
	expect(t, admin.send("DELETE", fmt.Sprintf("/api/admin/blocks/%d", int(id)), nil), 204)
	expect(t, e.client("203.0.113.77").get("/api/config"), 200)

	expect(t, admin.send("DELETE", "/api/admin/topics/private", nil), 204)
	expect(t, admin.get("/api/admin/topics/private"), 404)

	settings := string(admin.get("/api/admin/settings").body)
	if strings.Contains(settings, "s3cret-password!") || strings.Contains(settings, "argon2id") || !strings.Contains(settings, "MAX_FILE_MB") {
		t.Fatal("settings wrong or leaking")
	}
	act := admin.get("/api/admin/activity?kind=admin").json(t)["activity"].([]any)
	if len(act) < 3 {
		t.Fatalf("admin actions not recorded: %v", act)
	}
	expect(t, admin.get("/api/admin/logs"), 200)

	expect(t, admin.send("POST", "/api/admin/logout", nil), 204)
	expect(t, admin.get("/api/admin/overview"), 401)
}

func TestAdminBeforeSetup(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/admin/login", map[string]string{"username": "a", "password": "b"}), 404)
	expect(t, c.get("/api/admin/overview"), 404)
	if c.get("/api/config").json(t)["admin_enabled"] != false {
		t.Fatal("admin_enabled before setup")
	}
}

func TestAdminLoginLimit(t *testing.T) {
	e := newEnv(t, map[string]string{"RATE_ADMIN_LOGIN": "2/15m"})
	e.addAdmin("boss", "the-right-password", "")
	c := e.client("203.0.113.5")
	expect(t, c.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "x"}), 401)
	expect(t, c.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "x"}), 401)
	expect(t, c.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "the-right-password"}), 429)
}

func TestLiveEvents(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.1")
	expect(t, c.send("POST", "/api/topics", map[string]string{"name": "live"}), 201)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/api/topics/live/events", nil)
	req.Header.Set("X-Forwarded-For", c.ip)
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content type %s", res.Header.Get("Content-Type"))
	}
	lines := bufio.NewScanner(res.Body)
	waitFor := func(prefix string) string {
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), prefix) {
				return lines.Text()
			}
		}
		t.Fatalf("stream ended before %q", prefix)
		return ""
	}
	waitFor("event: hello")
	id := int(c.post("live", "pushed", nil).json(t)["message"].(map[string]any)["id"].(float64))
	waitFor("event: new")
	if data := waitFor("data:"); data != fmt.Sprintf(`data: {"id":%d}`, id) {
		t.Fatalf("data %q", data)
	}

	// Without access there's no stream.
	expect(t, e.client("198.51.100.2").get("/api/topics/live/events"), 403)
}

func TestStaticFrontend(t *testing.T) {
	e := newEnv(t, nil)
	e.app.Static = fstest.MapFS{
		"index.html":      {Data: []byte("<!doctype html><title>qs</title>")},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
		"favicon.ico":     {Data: []byte("ico")},
	}
	srv := e.app.Handler()
	get := func(p string) *http.Response {
		rec := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", p, nil)
		req.RemoteAddr = "198.51.100.1:1"
		srv.ServeHTTP(rec, req)
		return rec.Result()
	}
	for _, p := range []string{"/", "/t/abc", "/admin/topics"} {
		if r := get(p); r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
			t.Fatalf("%s: %d %s", p, r.StatusCode, r.Header.Get("Content-Type"))
		}
	}
	if r := get("/assets/app-1.js"); r.StatusCode != 200 || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset %d %v", r.StatusCode, r.Header)
	}
	if r := get("/assets/missing.js"); r.StatusCode != 404 {
		t.Fatalf("missing asset %d", r.StatusCode)
	}
	if r := get("/api/nothing"); r.StatusCode != 404 {
		t.Fatalf("api 404 %d", r.StatusCode)
	}
}
