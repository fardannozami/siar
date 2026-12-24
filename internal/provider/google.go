package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Google dipakai untuk masuk ke Siar (OpenID Connect), bukan untuk menerbitkan post.
type Google struct {
	ClientID, Secret, Redirect string
	AuthURLBase, TokenURL      string
}

func NewGoogle(id, secret, redirect string) *Google {
	return &Google{id, secret, redirect, "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token"}
}

type GoogleUser struct {
	ID, Email, Name string
	Verified        bool // email sudah diverifikasi Google
}

// AuthURL memakai PKCE; verifier disimpan pemanggil sampai Identify.
func (g *Google) AuthURL(state, nonce, verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return g.AuthURLBase + "?" + url.Values{
		"client_id": {g.ClientID}, "redirect_uri": {g.Redirect}, "response_type": {"code"},
		"scope": {"openid email profile"}, "state": {state}, "nonce": {nonce}, "prompt": {"select_account"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}.Encode()
}

// Identify menukar code dengan identitas pengguna. Tanda tangan ID token tidak
// diperiksa karena diterima langsung dari Google lewat TLS, sesuai panduannya.
func (g *Google) Identify(ctx context.Context, code, nonce, verifier string) (GoogleUser, error) {
	var v struct {
		IDToken string `json:"id_token"`
	}
	if _, err := call(ctx, request{method: http.MethodPost, url: g.TokenURL, form: url.Values{
		"client_id": {g.ClientID}, "client_secret": {g.Secret}, "grant_type": {"authorization_code"},
		"redirect_uri": {g.Redirect}, "code": {code}, "code_verifier": {verifier},
	}}, &v); err != nil {
		return GoogleUser{}, err
	}
	bad := errors.New("ID token Google tidak sah")
	parts := strings.Split(v.IDToken, ".")
	if len(parts) != 3 {
		return GoogleUser{}, bad
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return GoogleUser{}, bad
	}
	var c struct {
		Iss, Aud, Sub, Nonce, Email, Name string
		Exp                               int64
		Verified                          any `json:"email_verified"` // bool, kadang teks "true"
	}
	if json.Unmarshal(b, &c) != nil || c.Sub == "" || c.Aud != g.ClientID || nonce == "" || c.Nonce != nonce ||
		(c.Iss != "https://accounts.google.com" && c.Iss != "accounts.google.com") || time.Now().Unix() >= c.Exp {
		return GoogleUser{}, bad
	}
	return GoogleUser{c.Sub, strings.ToLower(c.Email), strings.TrimSpace(c.Name), c.Verified == true || c.Verified == "true"}, nil
}
