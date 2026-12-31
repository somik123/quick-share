package httpapi

import (
	"strings"
	"testing"

	"github.com/somik123/quick-share/backend/internal/auth"
)

const testSetupKey = "setup-key-0123456789abcdef"

func TestSetupLockedWithoutKey(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("198.51.100.20")
	st := c.get("/api/setup").json(t)
	if st["needed"] != true || st["key_set"] != false {
		t.Fatalf("setup state %v", st)
	}
	r := c.send("POST", "/api/setup/check", map[string]string{"key": ""})
	expect(t, r, 403)
	if r.json(t)["error"] != "no_setup_key" {
		t.Fatalf("%s", r.body)
	}
}

func TestSetupFlow(t *testing.T) {
	e := newEnv(t, map[string]string{"SETUP_KEY": testSetupKey})
	c := e.client("198.51.100.21")
	if st := c.get("/api/setup").json(t); st["needed"] != true || st["key_set"] != true {
		t.Fatalf("setup state %v", st)
	}
	expect(t, c.send("POST", "/api/setup/check", map[string]string{"key": "wrong-key-wrong-key"}), 403)
	expect(t, c.send("POST", "/api/setup/check", map[string]string{"key": testSetupKey}), 204)

	totp := c.send("POST", "/api/setup/totp", map[string]string{"key": testSetupKey, "username": "boss"}).json(t)
	secret, _ := totp["secret"].(string)
	if len(secret) < 16 || !strings.HasPrefix(totp["link"].(string), "otpauth://totp/") {
		t.Fatalf("totp %v", totp)
	}
	base := map[string]string{"key": testSetupKey, "username": "boss", "password": "short"}
	expect(t, c.send("POST", "/api/setup", base), 400) // password too short
	base["password"] = "a-long-enough-password"
	base["totp_secret"] = secret
	base["code"] = "000000"
	if r := c.send("POST", "/api/setup", base); r.status != 400 || r.json(t)["error"] != "bad_code" {
		t.Fatalf("wrong code accepted: %d %s", r.status, r.body)
	}
	base["code"], _ = auth.TOTPCode(secret, e.now)
	expect(t, c.send("POST", "/api/setup", base), 200)

	// Logged in straight away; setup is closed now.
	if me := c.get("/api/admin/me").json(t); me["username"] != "boss" || me["totp"] != true {
		t.Fatalf("me %v", me)
	}
	expect(t, c.send("POST", "/api/setup", base), 409)
	expect(t, c.send("POST", "/api/setup/check", map[string]string{"key": testSetupKey}), 409)
	if c.get("/api/setup").json(t)["needed"] != false {
		t.Fatal("setup still needed")
	}

	// A new browser logs in with the second factor.
	other := e.client("198.51.100.22")
	login := map[string]string{"username": "boss", "password": "a-long-enough-password"}
	expect(t, other.send("POST", "/api/admin/login", login), 401)
	login["code"], _ = auth.TOTPCode(secret, e.now)
	expect(t, other.send("POST", "/api/admin/login", login), 200)
}

func TestSetupWithoutTOTP(t *testing.T) {
	e := newEnv(t, map[string]string{"SETUP_KEY": testSetupKey})
	c := e.client("198.51.100.23")
	expect(t, c.send("POST", "/api/setup", map[string]string{"key": testSetupKey, "username": " boss ",
		"password": "a-long-enough-password"}), 200)
	if me := c.get("/api/admin/me").json(t); me["username"] != "boss" || me["totp"] != false {
		t.Fatalf("me %v", me)
	}
}

func TestSetupKeyLimit(t *testing.T) {
	e := newEnv(t, map[string]string{"SETUP_KEY": testSetupKey, "RATE_ADMIN_LOGIN": "2/15m"})
	c := e.client("203.0.113.30")
	for i := 0; i < 2; i++ {
		expect(t, c.send("POST", "/api/setup/check", map[string]string{"key": "guess-guess-guess-" + string(rune('a'+i))}), 403)
	}
	expect(t, c.send("POST", "/api/setup/check", map[string]string{"key": testSetupKey}), 429)
	// The right key doesn't use up the allowance.
	d := e.client("203.0.113.31")
	for i := 0; i < 3; i++ {
		expect(t, d.send("POST", "/api/setup/check", map[string]string{"key": testSetupKey}), 204)
	}
}

func TestAdminResetKeepsData(t *testing.T) {
	e := newEnv(t, map[string]string{"SETUP_KEY": testSetupKey})
	e.addAdmin("boss", "a-long-enough-password", "")
	admin := e.client("198.51.100.24")
	expect(t, admin.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "a-long-enough-password"}), 200)
	expect(t, admin.send("POST", "/api/topics", map[string]string{"name": "keepme"}), 201)
	expect(t, admin.send("PUT", "/api/admin/settings", map[string]any{"values": map[string]string{"MAX_FILE_MB": "9"}}), 200)

	// What ADMIN_RESET does at start-up.
	had, err := e.app.Store.DeleteAdminAccount()
	if err != nil || !had {
		t.Fatal(had, err)
	}
	if err := e.app.LoadAccount(); err != nil {
		t.Fatal(err)
	}
	expect(t, admin.get("/api/admin/overview"), 404) // session gone, setup needed
	if _, err := e.app.Store.GetTopic("keepme"); err != nil {
		t.Fatal("topic lost:", err)
	}
	if saved, _ := e.app.Store.Settings(); saved["MAX_FILE_MB"] != "9" {
		t.Fatalf("settings lost: %v", saved)
	}
	expect(t, admin.send("POST", "/api/setup", map[string]string{"key": testSetupKey, "username": "newboss",
		"password": "another-long-password"}), 200)
}

func TestSettingsPage(t *testing.T) {
	e := newEnv(t, map[string]string{"PUBLIC_URL": "https://share.example.com"})
	e.addAdmin("boss", "a-long-enough-password", "")
	admin := e.client("198.51.100.25")
	expect(t, admin.send("POST", "/api/admin/login", map[string]string{"username": "boss", "password": "a-long-enough-password"}), 200)

	list := admin.get("/api/admin/settings").json(t)["settings"].([]any)
	found := map[string]map[string]any{}
	for _, s := range list {
		m := s.(map[string]any)
		found[m["name"].(string)] = m
	}
	if found["MAX_FILE_MB"]["editable"] != true || found["MAX_FILE_MB"]["group"] == "" ||
		found["PUBLIC_URL"]["editable"] != false || found["RATE_POST"]["default"] != "30/1m" {
		t.Fatalf("settings list %v %v %v", found["MAX_FILE_MB"], found["PUBLIC_URL"], found["RATE_POST"])
	}
	if found["SETUP_KEY"]["value"] != "(not set)" {
		t.Fatalf("setup key shown %v", found["SETUP_KEY"])
	}

	// Bad values: all reported, nothing saved.
	r := admin.send("PUT", "/api/admin/settings", map[string]any{"values": map[string]string{
		"MAX_FILE_MB": "lots", "RATE_POST": "fast", "IMAGE_MAX_PX": "500"}})
	expect(t, r, 400)
	fields := r.json(t)["fields"].(map[string]any)
	if fields["MAX_FILE_MB"] == nil || fields["RATE_POST"] == nil || fields["IMAGE_MAX_PX"] != nil {
		t.Fatalf("fields %v", fields)
	}
	if saved, _ := e.app.Store.Settings(); len(saved) != 0 {
		t.Fatalf("saved despite errors: %v", saved)
	}
	expect(t, admin.send("PUT", "/api/admin/settings", map[string]any{"values": map[string]string{"PUBLIC_URL": "https://x.example"}}), 400)

	// Good values apply at once: limits, the public config, the rate limiters.
	r = admin.send("PUT", "/api/admin/settings", map[string]any{"values": map[string]string{
		"MAX_FILE_MB": "7", "RATE_POST": "1/1h", "IMAGE_MAX_PX": "1024"}}) // 1024 = default: not stored
	expect(t, r, 200)
	if saved, _ := e.app.Store.Settings(); saved["MAX_FILE_MB"] != "7" || saved["RATE_POST"] != "1/1h" || len(saved) != 2 {
		t.Fatalf("saved %v", saved)
	}
	if got := admin.get("/api/config").json(t)["max_file_mb"]; got != float64(7) {
		t.Fatalf("max_file_mb %v", got)
	}
	u := e.client("198.51.100.26")
	expect(t, u.send("POST", "/api/topics", map[string]string{"name": "ratetest"}), 201)
	expect(t, u.post("ratetest", "one", nil), 201)
	expect(t, u.post("ratetest", "two", nil), 429)

	// "" goes back to the default.
	expect(t, admin.send("PUT", "/api/admin/settings", map[string]any{"values": map[string]string{"RATE_POST": ""}}), 200)
	if saved, _ := e.app.Store.Settings(); saved["RATE_POST"] != "" || saved["MAX_FILE_MB"] != "7" {
		t.Fatalf("saved %v", saved)
	}
	act := admin.get("/api/admin/activity?kind=admin").json(t)["activity"].([]any)
	if !strings.Contains(string(admin.get("/api/admin/activity?kind=admin").body), "changed settings: MAX_FILE_MB, RATE_POST") {
		t.Fatalf("settings change not recorded: %v", act)
	}
}

func TestAccountPasswordAndTOTP(t *testing.T) {
	e := newEnv(t, nil)
	e.addAdmin("boss", "first-long-password", "")
	a1, a2 := e.client("198.51.100.27"), e.client("198.51.100.28")
	login := map[string]string{"username": "boss", "password": "first-long-password"}
	expect(t, a1.send("POST", "/api/admin/login", login), 200)
	expect(t, a2.send("POST", "/api/admin/login", login), 200)

	expect(t, a1.send("PUT", "/api/admin/account/password", map[string]string{"current": "nope", "new": "second-long-password"}), 403)
	expect(t, a1.send("PUT", "/api/admin/account/password", map[string]string{"current": "first-long-password", "new": "short"}), 400)
	expect(t, a1.send("PUT", "/api/admin/account/password", map[string]string{"current": "first-long-password", "new": "second-long-password"}), 204)
	expect(t, a1.get("/api/admin/me"), 200) // this session stays
	expect(t, a2.get("/api/admin/me"), 401) // others are logged out
	expect(t, a2.send("POST", "/api/admin/login", login), 401)
	login["password"] = "second-long-password"
	expect(t, a2.send("POST", "/api/admin/login", login), 200)

	secret := a1.send("POST", "/api/admin/account/totp/new", nil).json(t)["secret"].(string)
	code, _ := auth.TOTPCode(secret, e.now)
	expect(t, a1.send("PUT", "/api/admin/account/totp", map[string]string{"password": "wrong", "secret": secret, "code": code}), 403)
	expect(t, a1.send("PUT", "/api/admin/account/totp", map[string]string{"password": "second-long-password", "secret": secret, "code": "123"}), 400)
	expect(t, a1.send("PUT", "/api/admin/account/totp", map[string]string{"password": "second-long-password", "secret": secret, "code": code}), 204)
	if a1.get("/api/admin/me").json(t)["totp"] != true {
		t.Fatal("totp not on")
	}
	a3 := e.client("198.51.100.29")
	expect(t, a3.send("POST", "/api/admin/login", login), 401)
	login["code"] = code
	expect(t, a3.send("POST", "/api/admin/login", login), 200)

	expect(t, a1.send("PUT", "/api/admin/account/totp", map[string]string{"password": "second-long-password", "secret": ""}), 204)
	if a1.get("/api/admin/me").json(t)["totp"] != false {
		t.Fatal("totp still on")
	}
}
