package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/fardannozami/siar/internal/ai"
	"github.com/fardannozami/siar/internal/store"
)

type aiOut struct {
	Provider string     `json:"provider"` // kosong = belum diatur
	BaseURL  string     `json:"base_url"`
	Model    string     `json:"model"`
	KeyHint  string     `json:"key_hint"` // empat karakter terakhir
	Models   []ai.Model `json:"models,omitempty"`
}

func viewAI(a store.AISettings, ms []ai.Model) aiOut {
	hint := ""
	if len(a.Key) >= 12 {
		hint = a.Key[len(a.Key)-4:]
	}
	return aiOut{a.Provider, a.BaseURL, a.Model, hint, ms}
}

func (s *Server) getAI(w http.ResponseWriter, r *http.Request, u store.User) error {
	a, err := s.Store.GetAISettings(r.Context(), u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return reply(w, http.StatusOK, viewAI(a, nil))
}

// saveAI memeriksa kunci ke layanannya sebelum menyimpan, lalu mengirim daftar model.
func (s *Server) saveAI(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct {
		Provider string `json:"provider"`
		BaseURL  string `json:"base_url"`
		Model    string `json:"model"`
		Key      string `json:"key"`
	}
	if err := read(w, r, &in); err != nil {
		return err
	}
	a := store.AISettings{Provider: in.Provider, Model: strings.TrimSpace(in.Model), Key: strings.TrimSpace(in.Key)}
	if a.Provider == "other" {
		a.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	}
	if len(a.Key) > 1000 || len(a.Model) > 200 || len(a.BaseURL) > 500 || strings.ContainsAny(a.Key, "\r\n\t ") {
		return fail(http.StatusUnprocessableEntity, "kunci API, model, atau alamatnya tidak valid")
	}
	old, err := s.Store.GetAISettings(r.Context(), u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	// Kunci lama hanya dipakai lagi untuk tujuan yang sama, supaya tidak pernah terkirim ke alamat lain.
	if a.Key == "" && old.Provider == a.Provider && old.BaseURL == a.BaseURL {
		a.Key = old.Key
	}
	c, err := ai.New(a, s.Config.AILocal)
	if err != nil {
		return upstream(err)
	}
	ms, err := c.Models(r.Context())
	if err != nil {
		return upstream(err)
	}
	if a.Model == "" {
		a.Model = ai.Default(a.Provider, ms)
	} else if !slices.ContainsFunc(ms, func(m ai.Model) bool { return m.ID == a.Model }) {
		return fail(http.StatusUnprocessableEntity, "model itu tidak tersedia untuk kunci ini")
	}
	if err := s.Store.SaveAISettings(r.Context(), u.ID, a); err != nil {
		return err
	}
	return reply(w, http.StatusOK, viewAI(a, ms))
}

func (s *Server) aiModels(w http.ResponseWriter, r *http.Request, u store.User) error {
	a, err := s.Store.GetAISettings(r.Context(), u.ID)
	if err != nil {
		return err
	}
	c, err := ai.New(a, s.Config.AILocal)
	if err != nil {
		return upstream(err)
	}
	ms, err := c.Models(r.Context())
	if err != nil {
		return upstream(err)
	}
	return reply(w, http.StatusOK, viewAI(a, ms))
}

func (s *Server) deleteAI(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.Store.DeleteAISettings(r.Context(), u.ID); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}
