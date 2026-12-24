package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fardannozami/siar/internal/ai"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
)

type personaOut struct {
	store.Persona
	Ready bool `json:"ready"` // layanan AI sudah diatur
}

func (s *Server) sendPersona(w http.ResponseWriter, r *http.Request, u store.User, p store.Persona) error {
	a, err := worker.Writer(r.Context(), s.Store, u.ID, s.Config.AILocal)
	if err != nil {
		return upstream(err)
	}
	return reply(w, http.StatusOK, personaOut{p, a != nil})
}

func (s *Server) getPersona(w http.ResponseWriter, r *http.Request, u store.User) error {
	c, err := s.Store.GetChannel(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	p, err := s.Store.GetPersona(r.Context(), c.ID)
	if err != nil {
		return err
	}
	return s.sendPersona(w, r, u, p)
}

// readPersona membaca dan memeriksa pilihan pengguna dari isi permintaan.
func readPersona(in *store.Persona) error {
	in.Persona, in.Facts, in.Pasted = strings.TrimSpace(in.Persona), strings.TrimSpace(in.Facts), clean(in.Pasted)
	long := func(v string) bool { return utf8.RuneCountInString(v) > 500 }
	msg := ""
	switch {
	case in.Custom && in.Persona == "":
		msg = "tulis personanya dulu"
	case utf8.RuneCountInString(in.Persona) > 3000:
		msg = "persona maksimal 3.000 karakter"
	case utf8.RuneCountInString(in.Facts) > 5000:
		msg = "info untuk AI maksimal 5.000 karakter"
	case len(in.Pasted) > 50 || slices.ContainsFunc(in.Pasted, long):
		msg = "maksimal 50 contoh balasan, masing-masing 500 karakter"
	}
	if msg != "" {
		return fail(http.StatusUnprocessableEntity, msg)
	}
	return nil
}

func (s *Server) savePersona(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in store.Persona
	if err := read(w, r, &in); err != nil {
		return err
	}
	if err := readPersona(&in); err != nil {
		return err
	}
	c, err := s.Store.GetChannel(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	in.ChannelID = c.ID
	if err := s.Store.SavePersona(r.Context(), in); err != nil {
		return err
	}
	p, err := s.Store.GetPersona(r.Context(), c.ID)
	if err != nil {
		return err
	}
	return s.sendPersona(w, r, u, p)
}

// voiceChannel menyiapkan kanal untuk dipelajari atau dicoba dengan AI.
func (s *Server) voiceChannel(ctx context.Context, u store.User, id string) (c store.Channel, a *ai.Client, rep provider.Replier, t provider.Token, err error) {
	if a, err = s.writer(ctx, u); err != nil {
		return
	}
	c, rep, t, err = s.replyChannel(ctx, u, id)
	if err == nil && !rep.CanReply(c.Scopes) {
		err = fail(http.StatusUnprocessableEntity, "akun ini belum memberi izin membaca komentar")
	}
	return
}

func (s *Server) learnPersona(w http.ResponseWriter, r *http.Request, u store.User) error {
	c, a, rep, t, err := s.voiceChannel(r.Context(), u, r.PathValue("id"))
	if err != nil {
		return upstream(err)
	}
	// Prosesnya bisa puluhan detik, jadi tahapnya dikirim satu baris JSON tiap kali.
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	send := func(v any) {
		_ = json.NewEncoder(w).Encode(v)
		_ = http.NewResponseController(w).Flush()
	}
	p, err := worker.Learn(r.Context(), s.Store, a, rep, t, c.ID, c.Username, func(text string) { send(map[string]string{"step": text}) })
	if err != nil { // statusnya sudah terkirim, jadi kegagalan ikut dalam aliran
		msg := "terjadi kesalahan di server"
		if ae, ok := errors.AsType[*apiError](upstream(err)); ok {
			msg = ae.Msg
		} else if r.Context().Err() == nil {
			slog.Error("gagal mempelajari gaya", "channel", c.ID, "err", err)
		}
		send(map[string]string{"error": msg})
		return nil
	}
	send(map[string]any{"result": personaOut{p, true}})
	return nil
}

// tryPersona menulis contoh balasan memakai isian yang belum disimpan. Tidak ada yang terkirim.
func (s *Server) tryPersona(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct {
		store.Persona
		Comment string `json:"comment"`
	}
	if err := read(w, r, &in); err != nil {
		return err
	}
	if err := readPersona(&in.Persona); err != nil {
		return err
	}
	if in.Comment = strings.TrimSpace(in.Comment); in.Comment == "" {
		return fail(http.StatusUnprocessableEntity, "tulis contoh komentarnya dulu")
	}
	c, a, rep, t, err := s.voiceChannel(r.Context(), u, r.PathValue("id"))
	if err != nil {
		return upstream(err)
	}
	p, err := s.Store.GetPersona(r.Context(), c.ID)
	if err == nil && p.LearnedAt == nil && !in.Custom {
		p, err = worker.Learn(r.Context(), s.Store, a, rep, t, c.ID, c.Username, func(string) {})
	}
	if err != nil {
		return upstream(err)
	}
	p.Custom, p.Persona, p.Facts, p.Pasted = in.Custom, in.Persona.Persona, in.Facts, in.Pasted
	d, err := a.Reply(r.Context(), p, ai.Comment{Author: "penonton", Text: in.Comment})
	if err != nil {
		return upstream(err)
	}
	d.Text = strings.ReplaceAll(d.Text, "{username}", "@penonton")
	return reply(w, http.StatusOK, d)
}

// writer mengambil layanan AI pengguna atau menjelaskan bahwa belum diatur.
func (s *Server) writer(ctx context.Context, u store.User) (*ai.Client, error) {
	a, err := worker.Writer(ctx, s.Store, u.ID, s.Config.AILocal)
	if err == nil && a == nil {
		err = fail(http.StatusUnprocessableEntity, "layanan AI belum diatur; isi kunci API-nya di halaman Balasan AI")
	}
	return a, upstream(err)
}

// upstream meneruskan pesan platform atau AI yang memang ditulis untuk pengguna.
func upstream(err error) error {
	if pe, ok := errors.AsType[*provider.Error](err); ok {
		return fail(http.StatusBadGateway, pe.Msg)
	}
	if ae, ok := errors.AsType[*ai.Error](err); ok {
		return fail(http.StatusUnprocessableEntity, ae.Error())
	}
	return err
}
