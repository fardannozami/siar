package httpapi_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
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

// Cookie yang sudah telanjur dicuri ikut mati walau pemiliknya memakai sesi yang sama.
func TestStolenCookie(t *testing.T) {
	e := newEnv(t)
	base, err := url.Parse(e.base)
	must(t, err)
	steal := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		jar.SetCookies(base, e.c.Jar.Cookies(base))
		return &http.Client{Jar: jar}
	}
	for path, in := range map[string]any{
		"/api/account/logout-others": nil,
		"/api/account/password":      map[string]string{"current": "rahasia-sekali", "new": "rahasia-sekali"},
	} {
		thief := steal()
		e.call(thief, "GET", "/api/me", nil, 200, nil)
		e.call(e.c, "POST", path, in, 200, nil)
		e.call(thief, "GET", "/api/me", nil, 401, nil)
		e.call(e.c, "GET", "/api/me", nil, 200, nil)
	}
}

// Sesi yang dicuri tidak boleh berubah menjadi token yang berlaku selamanya.
func TestTokenNeedsPassword(t *testing.T) {
	e := newEnv(t)
	e.call(e.c, "POST", "/api/tokens", map[string]string{"name": "Curian"}, 422, nil)
	e.call(e.c, "POST", "/api/tokens", map[string]string{"name": "Curian", "password": "salah"}, 422, nil)
	var ts []apiToken
	if e.call(e.c, "GET", "/api/tokens", nil, 200, &ts); len(ts) != 0 {
		t.Fatal(ts)
	}
	e.token(e.c)
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	get := func() http.Header {
		res, err := http.Get(e.base + "/healthz")
		must(t, err)
		res.Body.Close()
		return res.Header
	}
	if h := get(); !strings.Contains(h.Get("Content-Security-Policy"), "form-action 'self'") {
		t.Fatal(h)
	}
	old := e.srv.Config.PublicURL
	for u, want := range map[string]bool{"http://localhost:8080": false, "https://siar.example.com": true} {
		e.srv.Config.PublicURL = u
		if got := get().Get("Strict-Transport-Security") != ""; got != want {
			t.Fatalf("%s: HSTS %v", u, got)
		}
	}
	e.srv.Config.PublicURL = old
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	cred := map[string]string{"email": "ganti@test.dev", "name": "Ganti", "password": "rahasia-sekali"}
	open := func(path string, want int) *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		e.call(c, "POST", path, cred, want, nil)
		return c
	}
	others := func(c *http.Client, want int) {
		t.Helper()
		var out struct {
			N int `json:"other_sessions"`
		}
		if e.call(c, "GET", "/api/account", nil, 200, &out); out.N != want {
			t.Fatalf("sesi lain %d, ingin %d", out.N, want)
		}
	}
	a, b := open("/api/auth/register", 200), open("/api/auth/login", 200)
	others(a, 1)
	e.call(a, "POST", "/api/account/logout-others", nil, 200, nil)
	e.call(b, "GET", "/api/me", nil, 401, nil)
	e.call(e.c, "GET", "/api/me", nil, 200, nil) // pengguna lain tidak terpengaruh

	b = open("/api/auth/login", 200)
	change := func(current, next string, want int) {
		t.Helper()
		e.call(a, "POST", "/api/account/password", map[string]string{"current": current, "new": next}, want, nil)
	}
	change("salah", "kata-sandi-baru", 422)
	change("rahasia-sekali", "pendek", 422)
	change("rahasia-sekali", "kata-sandi-baru", 200)
	others(a, 0)
	e.call(b, "GET", "/api/me", nil, 401, nil)
	open("/api/auth/login", 401)
	cred["password"] = "kata-sandi-baru"
	open("/api/auth/login", 200)
	e.call(&http.Client{}, "POST", "/api/account/password", nil, 401, nil)
	for range 8 {
		change("salah", "kata-sandi-baru", 422)
	}
	change("salah", "kata-sandi-baru", 429)
}
