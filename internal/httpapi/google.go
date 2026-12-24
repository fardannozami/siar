package httpapi

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
)

const googleCookie = "siar_google"

// Kode alasan gagal; teksnya ada di web/src/google.ts.
const (
	googleFailed     = "failed"
	googleDenied     = "denied"
	googleUnverified = "unverified"
	googleClosed     = "closed"
	googleExists     = "exists"
	googleUsed       = "used"
)

// startGoogle menyimpan state, nonce, dan verifier di cookie browser ini saja,
// jadi callback tidak bisa dipakai dari browser lain.
func (s *Server) startGoogle(w http.ResponseWriter, mode string) string {
	state, nonce, verifier := secret.Random(), secret.Random(), secret.Random()
	s.setGoogleCookie(w, strings.Join([]string{mode, state, nonce, verifier}, "."), 600)
	return s.Google.AuthURL(state, nonce, verifier)
}

func (s *Server) setGoogleCookie(w http.ResponseWriter, v string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: googleCookie, Value: v, Path: "/api/auth/google", MaxAge: maxAge,
		HttpOnly: true, Secure: s.Config.Secure(), SameSite: http.SameSiteLaxMode})
}

func (s *Server) googleLogin(w http.ResponseWriter, r *http.Request) error {
	if s.Google == nil {
		return fail(http.StatusNotFound, "login Google belum dikonfigurasi di server")
	}
	http.Redirect(w, r, s.startGoogle(w, "login"), http.StatusFound)
	return nil
}

// googleLink memulai penghubungan akun Google; butuh kata sandi karena menambah cara masuk.
func (s *Server) googleLink(w http.ResponseWriter, r *http.Request, u store.User) error {
	if s.Google == nil {
		return fail(http.StatusNotFound, "login Google belum dikonfigurasi di server")
	}
	var in struct{ Password string }
	if err := read(w, r, &in); err != nil {
		return err
	}
	if _, err := s.reauth(r, u, in.Password); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]string{"url": s.startGoogle(w, "link")})
}

func (s *Server) googleUnlink(w http.ResponseWriter, r *http.Request, u store.User) error {
	err := s.Store.UnlinkGoogle(r.Context(), u.ID)
	if errors.Is(err, store.ErrConflict) {
		return fail(http.StatusConflict, "buat kata sandi dulu supaya Anda tetap bisa masuk")
	} else if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// googleCallback dibuka langsung oleh browser, jadi hasilnya selalu berupa redirect.
func (s *Server) googleCallback(w http.ResponseWriter, r *http.Request) {
	mode, reason := s.finishGoogle(w, r)
	s.setGoogleCookie(w, "", -1)
	to, q := "/", url.Values{}
	if mode == "link" {
		to = "/account"
		q.Set("google", "linked")
	} else if reason != "" {
		to = "/login"
	}
	if reason != "" {
		q.Set("google", reason)
	}
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) finishGoogle(w http.ResponseWriter, r *http.Request) (mode, reason string) {
	c, err := r.Cookie(googleCookie)
	if err != nil || s.Google == nil {
		return "", googleFailed
	}
	v, q := strings.Split(c.Value, "."), r.URL.Query()
	if len(v) != 4 || subtle.ConstantTimeCompare([]byte(v[1]), []byte(q.Get("state"))) != 1 {
		return "", googleFailed
	}
	mode = v[0]
	if q.Get("error") != "" || q.Get("code") == "" {
		return mode, googleDenied
	}
	ctx, cancel := timeout(r, 30*time.Second)
	defer cancel()
	g, err := s.Google.Identify(ctx, q.Get("code"), v[2], v[3])
	if err != nil {
		slog.Warn("login Google gagal", "err", err)
		return mode, googleFailed
	}
	if mode == "link" {
		u, err := s.user(r)
		if err == nil {
			err = s.Store.LinkGoogle(ctx, u.ID, g.ID)
		}
		if errors.Is(err, store.ErrConflict) {
			return mode, googleUsed
		} else if err != nil {
			slog.Warn("akun Google gagal dihubungkan", "err", err)
			return mode, googleFailed
		}
		return mode, ""
	}

	u, err := s.Store.UserByGoogle(ctx, g.ID)
	if errors.Is(err, store.ErrNotFound) {
		if !g.Verified || g.Email == "" || len(g.Email) > maxEmail {
			return mode, googleUnverified
		}
		if g.Name == "" {
			g.Name, _, _ = strings.Cut(g.Email, "@")
		}
		u, err = s.Store.CreateUser(ctx, store.NewUser{Email: g.Email, Name: g.Name, GoogleID: g.ID}, !s.Config.AllowRegistration)
		// Email yang sama tidak otomatis dianggap orang yang sama: email pendaftar
		// dengan kata sandi tidak pernah diverifikasi. Pemiliknya menghubungkan dari halaman Akun.
		if errors.Is(err, store.ErrConflict) {
			return mode, googleExists
		} else if errors.Is(err, store.ErrNotFound) {
			if _, _, e := s.Store.UserByEmail(ctx, g.Email); e == nil {
				return mode, googleExists
			}
			return mode, googleClosed
		}
	}
	if err == nil {
		err = s.openSession(w, r, u)
	}
	if err != nil {
		slog.Error("login Google gagal", "err", err)
		return mode, googleFailed
	}
	return mode, ""
}
