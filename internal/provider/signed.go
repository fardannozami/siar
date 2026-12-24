package provider

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// Notifier dimiliki platform yang mengabari saat pengguna mencabut izin atau
// meminta datanya dihapus.
type Notifier interface {
	// SignedUser memeriksa signed_request dan mengembalikan ID pengguna di dalamnya.
	SignedUser(signedRequest string) (string, error)
}

func (p *Instagram) SignedUser(s string) (string, error) { return signedUser(p.Secret, s) }
func (p *Threads) SignedUser(s string) (string, error)   { return signedUser(p.Secret, s) }

var errSigned = errors.New("signed_request tidak sah")

// signedUser membaca format Meta: base64url(HMAC-SHA256(payload)) + "." + payload,
// dengan payload berupa JSON dalam base64url.
func signedUser(secret, s string) (string, error) {
	sig, payload, ok := strings.Cut(s, ".")
	if !ok || secret == "" {
		return "", errSigned
	}
	decode := func(v string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(strings.TrimRight(v, "=")) }
	got, err := decode(sig)
	if err != nil {
		return "", errSigned
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	if !hmac.Equal(got, mac.Sum(nil)) {
		return "", errSigned
	}
	b, err := decode(payload)
	if err != nil {
		return "", errSigned
	}
	var v struct {
		Algorithm string      `json:"algorithm"`
		UserID    json.Number `json:"user_id"`
	}
	if json.Unmarshal(b, &v) != nil || !strings.EqualFold(v.Algorithm, "HMAC-SHA256") || v.UserID == "" {
		return "", errSigned
	}
	return v.UserID.String(), nil
}
