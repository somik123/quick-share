// Package auth holds the small security building blocks: argon2id password hashes, HMAC-signed
// tokens, random ids, TOTP codes and avatar seeds.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// argon2id settings (OWASP minimum: 19 MiB, 2 passes, 1 thread).
const (
	argonMemoryKiB = 19 * 1024
	argonTime      = 2
	argonThreads   = 1
	argonKeyLen    = 32
)

// hashSlots limits how many password hashes run at once, so a flood of logins can't use up the
// server's memory (each hash takes ~19 MiB for a moment).
var hashSlots = make(chan struct{}, 4)

// HashPassword returns a PHC-format argon2id hash ("$argon2id$v=19$m=...,t=...,p=...$salt$hash").
func HashPassword(password string) string {
	salt := RandomBytes(16)
	hashSlots <- struct{}{}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	<-hashSlots
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemoryKiB, argonTime,
		argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// IsHash tells whether s looks like a hash made by HashPassword.
func IsHash(s string) bool { return strings.HasPrefix(s, "$argon2id$") }

// VerifyPassword checks password against a hash from HashPassword. Malformed hashes never match.
func VerifyPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 ||
		m > 1<<20 || t > 20 {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	hashSlots <- struct{}{}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	<-hashSlots
	return subtle.ConstantTimeCompare(got, want) == 1
}

// EqualStrings compares two strings in constant time (for the length of the longer one).
func EqualStrings(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// RandomBytes returns n bytes from the system's secure random source.
func RandomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported systems
	}
	return b
}

// RandomID returns a random URL-safe id carrying n random bytes.
func RandomID(n int) string { return base64.RawURLEncoding.EncodeToString(RandomBytes(n)) }

// RandomHex returns n random bytes as hex.
func RandomHex(n int) string { return hex.EncodeToString(RandomBytes(n)) }

// SHA256Hex is the hex SHA-256 of s (for storing tokens: the database never holds the token itself).
func SHA256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// Signer makes and checks HMAC-SHA256-signed tokens. Each purpose gets its own derived key, so a
// token made for one use is never accepted for another.
type Signer struct{ secret []byte }

func NewSigner(secret []byte) *Signer { return &Signer{secret: secret} }

func (s *Signer) key(purpose string) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte("quick-share/" + purpose))
	return m.Sum(nil)
}

func (s *Signer) mac(purpose, data string) string {
	m := hmac.New(sha256.New, s.key(purpose))
	m.Write([]byte(data))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Sign returns "<fields joined by '.'>.<expiry>.<signature>".
func (s *Signer) Sign(purpose string, expires time.Time, fields ...string) string {
	data := strings.Join(append(fields, strconv.FormatInt(expires.Unix(), 10)), ".")
	return data + "." + s.mac(purpose, data)
}

// ErrBadToken is returned for a token that is malformed, forged or expired.
var ErrBadToken = errors.New("bad or expired token")

// Verify checks a token from Sign and returns its fields (without the expiry).
func (s *Signer) Verify(purpose, token string, now time.Time) ([]string, error) {
	i := strings.LastIndexByte(token, '.')
	if i < 0 {
		return nil, ErrBadToken
	}
	data, sig := token[:i], token[i+1:]
	if !hmac.Equal([]byte(sig), []byte(s.mac(purpose, data))) {
		return nil, ErrBadToken
	}
	parts := strings.Split(data, ".")
	exp, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil || now.Unix() >= exp {
		return nil, ErrBadToken
	}
	return parts[:len(parts)-1], nil
}

// AvatarSeed is the seed for a message's avatar picture: the same name from the same device gives
// the same picture, and nobody can copy someone else's without their device id.
func (s *Signer) AvatarSeed(name, deviceID string) string {
	return s.mac("avatar", strings.ToLower(name)+"\x00"+deviceID)[:24]
}
