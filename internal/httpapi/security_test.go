package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestLoginLongInput(t *testing.T) {
	e := newEnv(t)
	for range 60 { // ditolak sebelum dicatat, jadi tidak pernah menjadi 429
		e.call(e.c, "POST", "/api/auth/login", map[string]string{"email": strings.Repeat("a", 300), "password": "x"}, 401, nil)
	}
}

// from meniru pengunjung beralamat tertentu di balik tunnel.
type from string

func (f from) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header["X-Forwarded-For"] = []string{"1.2.3.4", string(f)}
	return http.DefaultTransport.RoundTrip(r)
}

func TestLoginLockout(t *testing.T) {
	e := newEnv(t)
	attacker, owner := &http.Client{Transport: from("203.0.113.9")}, &http.Client{Transport: from("198.51.100.7")}
	cred := map[string]string{"email": "pemilik@test.dev", "name": "Pemilik", "password": "rahasia-sekali"}
	e.call(owner, "POST", "/api/auth/register", cred, 200, nil)
	wrong := map[string]string{"email": cred["email"], "password": "salah"}
	for range 10 {
		e.call(attacker, "POST", "/api/auth/login", wrong, 401, nil)
	}
	e.call(attacker, "POST", "/api/auth/login", cred, 429, nil)
	e.call(owner, "POST", "/api/auth/login", cred, 200, nil)
}
