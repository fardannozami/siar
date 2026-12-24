package httpapi

import (
	"net/http"

	"golang.org/x/crypto/bcrypt"

	"github.com/fardannozami/siar/internal/store"
)

func (s *Server) account(w http.ResponseWriter, r *http.Request, u store.User) error {
	n, err := s.Store.OtherSessions(r.Context(), u.ID, sessionToken(r))
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]int{"other_sessions": n})
}

// changePassword mengganti kata sandi dan mengeluarkan semua perangkat lain.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct{ Current, New string }
	if err := read(w, r, &in); err != nil {
		return err
	}
	if err := checkPassword(in.New); err != nil {
		return err
	}
	if !s.logins.allow(map[string]int{"pw:" + u.ID: 10}) {
		return fail(http.StatusTooManyRequests, "terlalu banyak percobaan; coba lagi dalam 15 menit")
	}
	_, old, err := s.Store.UserByEmail(r.Context(), u.Email)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(old), []byte(in.Current)) != nil {
		return fail(http.StatusUnprocessableEntity, "kata sandi saat ini salah") // bukan 401: sesinya masih sah
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.New), bcryptCost)
	if err != nil {
		return err
	}
	if err := s.Store.ChangePassword(r.Context(), u.ID, old, string(hash), sessionToken(r)); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) logoutOthers(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.Store.DeleteOtherSessions(r.Context(), u.ID, sessionToken(r)); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func checkPassword(p string) error {
	if len(p) < 10 || len(p) > 72 { // 72 byte = batas bcrypt
		return fail(http.StatusUnprocessableEntity, "kata sandi harus 10 sampai 72 karakter")
	}
	return nil
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}
