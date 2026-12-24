package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fardannozami/siar/internal/provider"
)

func TestGoogleLogin(t *testing.T) {
	e := newEnv(t)
	claims := map[string]any{}
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("client_secret") != "rahasia" || r.PostFormValue("code") != "kode" || r.PostFormValue("code_verifier") == "" {
			w.WriteHeader(400)
			return
		}
		b, _ := json.Marshal(claims)
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": "x." + base64.RawURLEncoding.EncodeToString(b) + ".y"})
	}))
	defer google.Close()
	e.srv.Google = provider.NewGoogle("klien", "rahasia", e.base+"/api/auth/google/callback")
	e.srv.Google.TokenURL = google.URL

	browser := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	get := func(c *http.Client, path string) string {
		t.Helper()
		res, err := c.Get(e.base + path)
		must(t, err)
		res.Body.Close()
		return res.Header.Get("Location")
	}
	// back meniru kembalinya browser dari Google.
	back := func(c *http.Client, auth string, change map[string]any) string {
		t.Helper()
		u, err := url.Parse(auth)
		must(t, err)
		clear(claims)
		for k, v := range map[string]any{"iss": "https://accounts.google.com", "aud": "klien", "exp": time.Now().Add(time.Hour).Unix(),
			"nonce": u.Query().Get("nonce"), "sub": "g1", "email": "Baru@Gmail.test", "email_verified": true, "name": "Baru"} {
			claims[k] = v
		}
		for k, v := range change {
			claims[k] = v
		}
		return get(c, "/api/auth/google/callback?code=kode&state="+u.Query().Get("state"))
	}
	login := func(c *http.Client, change map[string]any) string {
		t.Helper()
		return back(c, get(c, "/api/auth/google/start"), change)
	}

	// ID token yang tidak cocok tidak membuat sesi.
	for name, bad := range map[string]map[string]any{
		"aud": {"aud": "lain"}, "iss": {"iss": "https://jahat.test"}, "exp": {"exp": 1}, "nonce": {"nonce": "lama"}, "sub": {"sub": ""},
	} {
		c := browser()
		if to := login(c, bad); to != "/login?google=failed" {
			t.Errorf("%s: %s", name, to)
		}
		e.call(c, "GET", "/api/me", nil, 401, nil)
	}
	// State dari browser lain ditolak, dan cookie hanya sekali pakai.
	a, b := browser(), browser()
	auth := get(a, "/api/auth/google/start")
	get(b, "/api/auth/google/start")
	if to := back(b, auth, nil); to != "/login?google=failed" {
		t.Fatalf("state asing: %s", to)
	}
	if to := login(browser(), map[string]any{"email_verified": false}); to != "/login?google=unverified" {
		t.Fatalf("belum terverifikasi: %s", to)
	}

	// Pendaftaran baru, lalu masuk lagi walau email Google berubah.
	auth = get(a, "/api/auth/google/start")
	if to := back(a, auth, nil); to != "/" {
		t.Fatalf("daftar: %s", to)
	}
	if to := back(a, auth, nil); to != "/login?google=failed" {
		t.Fatalf("callback diulang: %s", to)
	}
	var me, again struct{ ID, Email string }
	e.call(a, "GET", "/api/me", nil, 200, &me)
	c := browser()
	if to := login(c, map[string]any{"email": "ganti@gmail.test"}); to != "/" {
		t.Fatalf("masuk lagi: %s", to)
	}
	if e.call(c, "GET", "/api/me", nil, 200, &again); again != me || me.Email != "baru@gmail.test" {
		t.Fatalf("akun berbeda: %+v %+v", me, again)
	}
	// Tanpa kata sandi, login biasa selalu gagal, juga dengan kata sandi tiruan pengaman waktu.
	for _, p := range []string{"", "siar-dummy-password"} {
		e.call(browser(), "POST", "/api/auth/login", map[string]string{"email": me.Email, "password": p}, 401, nil)
	}

	// Email yang sudah terdaftar tidak otomatis disambungkan.
	pass := map[string]string{"email": "lama@gmail.test", "name": "Lama", "password": "rahasia-sekali"}
	old := browser()
	e.call(old, "POST", "/api/auth/register", pass, 200, nil)
	lama := map[string]any{"sub": "g2", "email": "lama@gmail.test"}
	e.srv.Config.AllowRegistration = false
	if to := login(browser(), lama); to != "/login?google=exists" {
		t.Fatalf("email terdaftar: %s", to)
	}
	if to := login(browser(), map[string]any{"sub": "g3", "email": "asing@gmail.test"}); to != "/login?google=closed" {
		t.Fatalf("pendaftaran ditutup: %s", to)
	}
	link := func(c *http.Client, pw string, want int) string {
		var out struct{ URL string }
		e.call(c, "POST", "/api/account/google/link", map[string]string{"password": pw}, want, &out)
		return out.URL
	}
	link(old, "salah", 422)
	if to := back(old, link(old, "rahasia-sekali", 200), map[string]any{"sub": "g1"}); to != "/account?google=used" {
		t.Fatalf("akun Google milik orang lain: %s", to)
	}
	if to := back(old, link(old, "rahasia-sekali", 200), lama); to != "/account?google=linked" {
		t.Fatalf("hubungkan: %s", to)
	}
	if to := login(browser(), lama); to != "/" {
		t.Fatalf("masuk setelah dihubungkan: %s", to)
	}
	e.call(old, "POST", "/api/account/google/unlink", nil, 200, nil)
	if to := login(browser(), lama); to != "/login?google=exists" {
		t.Fatalf("setelah diputus: %s", to)
	}

	// Akun tanpa kata sandi: Google tidak bisa diputus, dan tindakan penting butuh sesi baru.
	e.call(a, "POST", "/api/account/google/unlink", nil, 409, nil)
	db, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	must(t, err)
	defer db.Close(context.Background())
	_, err = db.Exec(t.Context(), "UPDATE "+e.schema+".sessions SET expires_at = expires_at - interval '11 minutes' WHERE user_id = $1", me.ID)
	must(t, err)
	e.call(a, "POST", "/api/account/delete", map[string]string{}, 422, nil)
	e.call(a, "POST", "/api/account/password", map[string]string{"new": "kata-sandi-baru"}, 422, nil)
	fresh := browser()
	login(fresh, nil)
	e.call(fresh, "POST", "/api/account/password", map[string]string{"new": "kata-sandi-baru"}, 200, nil)
	e.call(browser(), "POST", "/api/auth/login", map[string]string{"email": me.Email, "password": "kata-sandi-baru"}, 200, nil)
	e.call(fresh, "POST", "/api/account/google/unlink", nil, 200, nil)

	e.srv.Google = nil
	e.call(browser(), "GET", "/api/auth/google/start", nil, 404, nil)
	if !strings.Contains(get(browser(), "/api/auth/google/callback"), "google=failed") {
		t.Fatal("callback tanpa konfigurasi")
	}
}
