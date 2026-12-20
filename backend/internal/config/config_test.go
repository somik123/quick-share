package config

import (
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
	if c.AdminEnabled() || c.RequireTopicPassword || !c.AllowTopicCreate || !c.AutoBlock {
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
		"EXPIRY_CHOICES": "60, 5, 60", "EXPIRY_DEFAULT": "5", "BANNED_WORDS": "-", "IP_ALLOWLIST": "1.2.3.4",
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
	if c.IPAllowlist[0].String() != "1.2.3.4/32" || c.AllowedCountries[1] != "MY" {
		t.Fatal(c.IPAllowlist, c.AllowedCountries)
	}
	if c.PublicOrigin() != "https://share.example.com" {
		t.Fatal(c.PublicOrigin())
	}
}

func TestSettingsHideSecrets(t *testing.T) {
	c, _ := Load(env(map[string]string{"ADMIN_USERNAME": "boss", "ADMIN_PASSWORD": "hunter2"}))
	found := false
	for _, s := range c.Settings() {
		if s.Name == "ADMIN_PASSWORD" {
			found = true
			if s.Value != "(set)" {
				t.Fatalf("password shown: %q", s.Value)
			}
		}
		if strings.Contains(s.Value, "hunter2") {
			t.Fatal("secret leaked")
		}
	}
	if !found {
		t.Fatal("ADMIN_PASSWORD missing from settings")
	}
}
