package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
)

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request, u store.User) error {
	ts, err := s.Store.ListAPITokens(r.Context(), u.ID)
	return list(w, ts, err)
}

// createToken mengembalikan token utuh sekali saja; setelah itu tidak bisa dilihat lagi.
// Butuh kata sandi karena token berlaku sampai dicabut, lebih lama dari sesi web.
func (s *Server) createToken(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct {
		Name, Password string
		ReadOnly       bool `json:"read_only"`
	}
	if err := read(w, r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n == 0 || n > 60 {
		return fail(http.StatusUnprocessableEntity, "nama wajib diisi, maksimal 60 karakter")
	}
	if _, err := s.reauth(r, u, in.Password); err != nil {
		return err
	}
	token := "siar_" + secret.Random()
	t, err := s.Store.CreateAPIToken(r.Context(), u.ID, in.Name, token, in.ReadOnly)
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, struct {
		store.APIToken
		Token string `json:"token"`
	}{t, token})
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.Store.DeleteAPIToken(r.Context(), u.ID, r.PathValue("id")); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}
