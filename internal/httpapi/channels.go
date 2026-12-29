package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
)

// platforms adalah semua platform yang didukung, termasuk yang belum dikonfigurasi.
var platforms = []struct{ id, name string }{
	{"instagram", "Instagram"}, {"threads", "Threads"}, {"youtube", "YouTube"}, {"tiktok", "TikTok"}, {"linkedin", "LinkedIn"},
}

func (s *Server) listProviders(w http.ResponseWriter, _ *http.Request, _ store.User) error {
	type item struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Configured bool   `json:"configured"`
	}
	var out []item
	for _, p := range platforms {
		_, ok := s.Providers.Get(p.id)
		out = append(out, item{p.id, p.name, ok})
	}
	if p, ok := s.Providers.Get("demo"); ok {
		out = append(out, item{p.ID(), p.Name(), true})
	}
	return reply(w, http.StatusOK, out)
}

func (s *Server) oauthStart(w http.ResponseWriter, r *http.Request, u store.User) error {
	p, ok := s.Providers.Get(r.PathValue("provider"))
	if !ok {
		return fail(http.StatusNotFound, "platform belum dikonfigurasi di server")
	}
	state := secret.Random()
	if err := s.Store.CreateOAuthState(r.Context(), state, u.ID, p.ID()); err != nil {
		return err
	}
	to, q := p.AuthURL(state), r.URL.Query()
	if an, ok := p.(provider.Analyst); ok && q.Has("metrics") {
		to = an.MetricsAuthURL(state, q.Has("replies"))
	} else if rep, ok := p.(provider.Replier); ok && q.Has("replies") {
		to = rep.ReplyAuthURL(state)
	}
	http.Redirect(w, r, to, http.StatusFound)
	return nil
}

// oauthCallback dibuka langsung oleh browser, jadi hasilnya selalu berupa redirect.
func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	q := url.Values{}
	if err := s.connect(r); err != nil {
		msg := "Gagal menghubungkan akun"
		if ae, ok := errors.AsType[*apiError](err); ok {
			msg = ae.Msg
		} else if pe, ok := errors.AsType[*provider.Error](err); ok {
			msg += ": " + pe.Msg
		}
		slog.Warn("oauth gagal", "provider", r.PathValue("provider"), "err", err)
		q.Set("error", msg)
	} else {
		q.Set("connected", r.PathValue("provider"))
	}
	http.Redirect(w, r, "/channels?"+q.Encode(), http.StatusSeeOther)
}

func (s *Server) connect(r *http.Request) error {
	u, err := s.user(r)
	if err != nil {
		return err
	}
	p, ok := s.Providers.Get(r.PathValue("provider"))
	if !ok {
		return fail(http.StatusNotFound, "platform belum dikonfigurasi")
	}
	q := r.URL.Query()
	if err := s.Store.ConsumeOAuthState(r.Context(), q.Get("state"), u.ID, p.ID()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fail(http.StatusBadRequest, "Sesi penghubungan kedaluwarsa; silakan ulangi")
		}
		return err
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		return fail(http.StatusBadRequest, "Izin tidak diberikan")
	}
	ctx, cancel := timeout(r, 90*time.Second)
	defer cancel()
	token, err := p.Exchange(ctx, q.Get("code"))
	if err != nil {
		return err
	}
	accounts, err := p.Accounts(ctx, token)
	if err != nil {
		return err
	}
	return s.Store.UpsertChannels(ctx, u.ID, p.ID(), token, accounts)
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request, u store.User) error {
	cs, err := s.Store.ListChannels(r.Context(), u.ID)
	for i := range cs {
		cs[i].Replies, cs[i].Metrics = s.replyAccess(cs[i]), s.metricAccess(cs[i])
		if _, rep, ok := s.replier(cs[i]); ok {
			_, cs[i].DM = rep.(provider.Messenger)
			cs[i].ReplyMax = rep.ReplyLimits().Text
		}
	}
	return list(w, cs, err)
}

// replyAccess kosong bila platformnya tidak mendukung balasan komentar.
func (s *Server) replyAccess(c store.Channel) string {
	_, rep, ok := s.replier(c)
	switch {
	case !ok:
		return ""
	case rep.CanReply(c.Scopes):
		return "ready"
	}
	return "needs_permission"
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request, u store.User) error {
	c, err := s.Store.GetChannel(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	// Token diambil sebelum dihapus. Gagal mencabut izin tidak boleh menahan pemutusan.
	p, _ := s.Providers.Get(c.Provider)
	rv, revocable := p.(provider.Revoker)
	var token provider.Token
	var revokeErr error
	if revocable {
		token, revokeErr = s.Store.FreshToken(r.Context(), c.ID, p, false)
	}
	if err := s.Store.Disconnect(r.Context(), u.ID, c.ID); err != nil {
		return err
	}
	if revocable && revokeErr == nil {
		revokeErr = rv.Revoke(context.WithoutCancel(r.Context()), token)
	}
	if revokeErr != nil {
		slog.Warn("izin di platform gagal dicabut", "provider", c.Provider, "channel", c.ID, "err", revokeErr)
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true, "revoke_failed": revokeErr != nil})
}

// creatorInfo mengambil opsi privasi terbaru, yang wajib ditampilkan menurut aturan TikTok.
func (s *Server) creatorInfo(w http.ResponseWriter, r *http.Request, u store.User) error {
	c, err := s.Store.GetChannel(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	p, _ := s.Providers.Get(c.Provider)
	tt, ok := p.(*provider.TikTok)
	if !ok {
		return fail(http.StatusBadRequest, "hanya untuk kanal TikTok")
	}
	token, err := s.Store.FreshToken(r.Context(), c.ID, tt, false)
	if err == nil {
		var info provider.CreatorInfo
		if info, err = tt.CreatorInfo(r.Context(), token.Access); err == nil {
			return reply(w, http.StatusOK, info)
		}
	}
	if pe, ok := errors.AsType[*provider.Error](err); ok {
		return fail(http.StatusBadGateway, pe.Msg)
	}
	return err
}
