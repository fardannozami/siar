package httpapi

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/fardannozami/siar/internal/secret"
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
	password, google, err := s.Store.Logins(r.Context(), u.ID)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"other_sessions": n, "only_user": only, "has_password": password, "google": google})
}

// reauth memastikan tindakan penting dilakukan pemilik akun, dan mengembalikan hash
// kata sandinya. Akun tanpa kata sandi harus baru saja masuk dengan Google.
func (s *Server) reauth(r *http.Request, u store.User, password string) (hash string, err error) {
	if !s.logins.allow(map[string]int{"pw:" + u.ID: 10}) {
		return "", fail(http.StatusTooManyRequests, "terlalu banyak percobaan; coba lagi dalam 15 menit")
	}
	if _, hash, err = s.Store.UserByEmail(r.Context(), u.Email); err != nil {
		return "", err
	}
	if hash == "" {
		fresh, err := s.Store.SessionYounger(r.Context(), sessionToken(r), sessionTTL, 10*time.Minute)
		if err == nil && !fresh {
			err = fail(http.StatusUnprocessableEntity, "demi keamanan, keluar lalu masuk lagi dengan Google, kemudian ulangi dalam 10 menit")
		}
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", fail(http.StatusUnprocessableEntity, "kata sandi salah") // bukan 401: sesinya masih sah
	}
	return hash, nil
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
	old, err := s.reauth(r, u, in.Current)
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.New), bcryptCost)
	if err != nil {
		return err
	}
	next := secret.Random()
	if err := s.Store.ChangePassword(r.Context(), u.ID, old, string(hash), sessionToken(r), next); err != nil {
		return err
	}
	s.setCookie(w, next, int(sessionTTL.Seconds()))
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) logoutOthers(w http.ResponseWriter, r *http.Request, u store.User) error {
	next := secret.Random()
	if err := s.Store.DeleteOtherSessions(r.Context(), u.ID, sessionToken(r), next); err != nil {
		return err
	}
	s.setCookie(w, next, int(sessionTTL.Seconds()))
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// deleteAccount menghapus akun dan semua datanya, termasuk berkas media di disk.
func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct{ Password string }
	if err := read(w, r, &in); err != nil {
		return err
	}
	if _, err := s.reauth(r, u, in.Password); err != nil {
		return err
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
