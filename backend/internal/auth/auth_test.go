package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h := HashPassword("correct horse")
	if !IsHash(h) || !VerifyPassword(h, "correct horse") {
		t.Fatal("hash doesn't verify")
	}
	if VerifyPassword(h, "wrong") || VerifyPassword("garbage", "x") || VerifyPassword("", "") {
		t.Fatal("wrong password accepted")
	}
	if HashPassword("a") == HashPassword("a") {
		t.Fatal("salt not random")
	}
}

func TestSigner(t *testing.T) {
	s := NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	now := time.Unix(1_000_000, 0)
	tok := s.Sign("topic", now.Add(time.Hour), "42", "1")
	f, err := s.Verify("topic", tok, now)
	if err != nil || len(f) != 2 || f[0] != "42" || f[1] != "1" {
		t.Fatalf("verify: %v %v", f, err)
	}
	if _, err := s.Verify("admin", tok, now); err == nil {
		t.Fatal("token accepted for another purpose")
	}
	if _, err := s.Verify("topic", tok, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired token accepted")
	}
	forged := strings.Replace(tok, "42.", "43.", 1)
	if _, err := s.Verify("topic", forged, now); err == nil {
		t.Fatal("forged token accepted")
	}
	other := NewSigner([]byte("another secret, also 32 bytes!!!"))
	if _, err := other.Verify("topic", tok, now); err == nil {
		t.Fatal("token accepted with another key")
	}
}

func TestAvatarSeed(t *testing.T) {
	s := NewSigner([]byte("k"))
	if s.AvatarSeed("Bob", "dev1") != s.AvatarSeed("bob", "dev1") {
		t.Fatal("seed should ignore case")
	}
	if s.AvatarSeed("bob", "dev1") == s.AvatarSeed("bob", "dev2") {
		t.Fatal("seed should depend on the device")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 test vector: secret "12345678901234567890", T=59 → 94287082 (last 6 digits 287082).
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	code, err := TOTPCode(secret, time.Unix(59, 0))
	if err != nil || code != "287082" {
		t.Fatalf("code %s %v", code, err)
	}
	if !CheckTOTP(secret, "287 082", time.Unix(59+30, 0)) {
		t.Fatal("previous step should be accepted")
	}
	if CheckTOTP(secret, "287082", time.Unix(59+120, 0)) {
		t.Fatal("old code accepted")
	}
	if !strings.HasPrefix(TOTPURL(NewTOTPSecret(), "admin", "quick-share"), "otpauth://totp/") {
		t.Fatal("bad url")
	}
}
