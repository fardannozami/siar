package httpapi

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"golang.org/x/crypto/bcrypt"

	"github.com/fardannozami/siar/internal/store"
)

func (s *Server) account(w http.ResponseWriter, r *http.Request, u store.User) error {
	n, err := s.Store.OtherSessions(r.Context(), u.ID, sessionToken(r))
	if err != nil {
		return err
	}
	only, err := s.Store.OnlyUser(r.Context(), u.ID)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"other_sessions": n, "only_user": only})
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

// deleteAccount menghapus akun dan semua datanya, termasuk berkas media di disk.
func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct{ Password string }
	if err := read(w, r, &in); err != nil {
		return err
	}
	if !s.logins.allow(map[string]int{"pw:" + u.ID: 10}) {
		return fail(http.StatusTooManyRequests, "terlalu banyak percobaan; coba lagi dalam 15 menit")
	}
	_, hash, err := s.Store.UserByEmail(r.Context(), u.Email)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		return fail(http.StatusUnprocessableEntity, "kata sandi salah")
	}
	files, err := s.Store.DeleteUser(r.Context(), u.ID)
	if errors.Is(err, store.ErrLocked) {
		return fail(http.StatusConflict, "ada post yang sedang diterbitkan; tunggu sampai selesai lalu coba lagi")
	} else if err != nil {
		return err
	}
	for _, f := range files {
		if err := s.Library.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Error("berkas media akun yang dihapus masih tertinggal", "file", f, "err", err)
		}
	}
	s.setCookie(w, "", -1)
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
