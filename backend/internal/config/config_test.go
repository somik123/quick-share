package config

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxFileMB != 100 || c.ImageMaxPx != 1024 || c.ExpiryDefault != 43200 || c.TopicMaxMB != 1024 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if got := c.ExpiryChoices; len(got) != 9 || got[3] != 2880 {
		t.Fatalf("expiry choices %v (2 days must be 2880)", got)
	}
	if c.RateOpenPerIP != (Rate{N: 10, Per: 10 * time.Minute}) {
		t.Fatalf("rate %v", c.RateOpenPerIP)
	}
	if c.SetupKeyOK() || c.AdminReset || c.RequireTopicPassword || !c.AllowTopicCreate || !c.AutoBlock {
		t.Fatal("wrong boolean defaults")
	}
	if len(c.TrustedProxies) != 6 || c.TimeZone.String() != "Asia/Singapore" {
		t.Fatalf("proxies %v tz %v", c.TrustedProxies, c.TimeZone)
	}
}

func TestBadValuesAreAllReported(t *testing.T) {
	_, err := Load(env(map[string]string{
		"MAX_FILE_MB": "lots", "RATE_POST": "fast", "DEV_ENV": "maybe", "EXPIRY_DEFAULT": "7",
		"TRUSTED_PROXIES": "not-an-ip", "PUBLIC_URL": "ftp://x",
	}))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, name := range []string{"MAX_FILE_MB", "RATE_POST", "DEV_ENV", "EXPIRY_DEFAULT", "TRUSTED_PROXIES", "PUBLIC_URL"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error doesn't mention %s: %v", name, err)
		}
	}
}

func TestOverrides(t *testing.T) {
	c, err := Load(env(map[string]string{
		"EXPIRY_CHOICES": "60, 5, 60", "EXPIRY_DEFAULT": "5", "BANNED_WORDS": "-", "RATE_API": "5/1d",
		"ALLOWED_COUNTRIES": "sg,my", "PUBLIC_URL": "https://share.example.com/",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.ExpiryChoices) != 2 || c.ExpiryChoices[0] != 5 {
		t.Fatalf("choices %v", c.ExpiryChoices)
	}
	if len(c.BannedWords) != 0 {
		t.Fatalf("banned %v", c.BannedWords)
	}
	if c.RateAPI != (Rate{N: 5, Per: 24 * time.Hour}) || c.RateAPI.String() != "5/1d" || c.AllowedCountries[1] != "MY" {
		t.Fatal(c.RateAPI, c.AllowedCountries)
	}
	if c.PublicOrigin() != "https://share.example.com" {
		t.Fatal(c.PublicOrigin())
	}
}

func TestSettingsHideSecrets(t *testing.T) {
	c, err := Load(env(map[string]string{"SETUP_KEY": "a-long-setup-key-123", "SECRET_KEY": "hunter2-hunter2"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range c.Settings(nil) {
		if (s.Name == "SETUP_KEY" || s.Name == "SECRET_KEY") && s.Value != "(set)" {
			t.Fatalf("%s shown: %q", s.Name, s.Value)
		}
		if strings.Contains(s.Value, "hunter2") || strings.Contains(s.Value, "setup-key") {
			t.Fatal("secret leaked")
		}
	}
}

func TestSetupKeyLength(t *testing.T) {
	if _, err := Load(env(map[string]string{"SETUP_KEY": "short"})); err == nil || !strings.Contains(err.Error(), "SETUP_KEY") {
		t.Fatalf("short key accepted: %v", err)
	}
}

func TestLookupSplitsComposeAndPage(t *testing.T) {
	envVars := env(map[string]string{"PUBLIC_URL": "https://a.example", "MAX_FILE_MB": "5"})
	c, err := Load(Lookup(envVars, map[string]string{"MAX_FILE_MB": "7", "PUBLIC_URL": "https://b.example"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "https://a.example" || c.MaxFileMB != 7 {
		t.Fatalf("public %q max %d", c.PublicURL, c.MaxFileMB)
	}
	if got := IgnoredEnv(envVars); len(got) != 1 || got[0] != "MAX_FILE_MB" {
		t.Fatalf("ignored %v", got)
	}
	if IsPage("PUBLIC_URL") || !IsPage("RATE_POST") || IsPage("GEO_API_URL") || IsPage("ALLOWED_COUNTRIES") {
		t.Fatal("groups wrong")
	}
	// The country filter comes from compose only: a value saved on the page is ignored.
	geo := Lookup(env(map[string]string{"ALLOWED_COUNTRIES": "SG"}), map[string]string{"ALLOWED_COUNTRIES": "US"})
	if geo("ALLOWED_COUNTRIES") != "SG" {
		t.Fatalf("ALLOWED_COUNTRIES from the page: %q", geo("ALLOWED_COUNTRIES"))
	}
}

func TestErrorsByField(t *testing.T) {
	_, err := Load(env(map[string]string{"MAX_FILE_MB": "x", "TOPIC_NAME_MIN": "9", "TOPIC_NAME_MAX": "4"}))
	var bad Errors
	if !errors.As(err, &bad) {
		t.Fatalf("%T %v", err, err)
	}
	m := bad.Map()
	if m["MAX_FILE_MB"] == "" || m["TOPIC_NAME_MIN"] == "" {
		t.Fatalf("%v", m)
	}
}

func TestEmptyListShownAsDash(t *testing.T) {
	c, _ := Load(env(map[string]string{"BANNED_WORDS": "-"}))
	for _, s := range c.Settings(nil) {
		if s.Name == "BANNED_WORDS" && s.Value != "-" {
			t.Fatalf("value %q", s.Value)
		}
	}
}
