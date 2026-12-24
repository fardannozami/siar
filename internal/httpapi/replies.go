package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

func (s *Server) replier(id string) (provider.Provider, provider.Replier, bool) {
	p, ok := s.Providers.Get(id)
	r, can := p.(provider.Replier)
	return p, r, ok && can
}

// replyChannel menyiapkan kanal beserta token untuk membaca post dan komentarnya.
func (s *Server) replyChannel(ctx context.Context, u store.User, id string) (c store.Channel, rep provider.Replier, t provider.Token, err error) {
	if c, err = s.Store.GetChannel(ctx, u.ID, id); err != nil {
		return c, nil, t, err
	}
	p, rep, ok := s.replier(c.Provider)
	if !ok {
		return c, nil, t, fail(http.StatusBadRequest, "platform ini belum mendukung balasan komentar")
	}
	t, err = s.Store.FreshToken(ctx, c.ID, p, false)
	return c, rep, t, err
}

// channelMedia menampilkan post terbaru di platform untuk dipilih di aturan.
func (s *Server) channelMedia(w http.ResponseWriter, r *http.Request, u store.User) error {
	_, rep, token, err := s.replyChannel(r.Context(), u, r.PathValue("id"))
	if err == nil {
		var ms []provider.MediaItem
		if ms, err = rep.RecentMedia(r.Context(), token); err == nil {
			return list(w, ms, nil)
		}
	}
	if pe, ok := errors.AsType[*provider.Error](err); ok {
		return fail(http.StatusBadGateway, pe.Msg)
	}
	return err
}

func (s *Server) listReplies(w http.ResponseWriter, r *http.Request, u store.User) error {
	rs, err := s.Store.ListAutoReplies(r.Context(), u.ID)
	return list(w, rs, err)
}

func (s *Server) replyLog(w http.ResponseWriter, r *http.Request, u store.User) error {
	ls, err := s.Store.ListReplyLog(r.Context(), u.ID)
	return list(w, ls, err)
}

func (s *Server) deleteReply(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.Store.DeleteAutoReply(r.Context(), u.ID, r.PathValue("id")); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) saveReply(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in store.AutoReply
	if err := read(w, r, &in); err != nil {
		return err
	}
	in.ID = r.PathValue("id")
	out, err := s.saveRule(r.Context(), u, in)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, out)
}

const (
	maxReply = 1000
	maxDM    = 950 // Instagram menghitung 1.000 byte setelah {username} terisi
)

// saveRule merapikan, memeriksa, lalu menyimpan aturan dari web maupun MCP.
func (s *Server) saveRule(ctx context.Context, u store.User, in store.AutoReply) (store.AutoReply, error) {
	in.Keywords, in.CommentReplies = clean(in.Keywords), clean(in.CommentReplies)
	in.DMText = strings.TrimSpace(in.DMText)
	if in.AI { // teksnya ditulis per komentar
		in.CommentReplies = []string{}
	}
	if in.Match == "any" {
		in.Keywords = []string{}
	}
	if in.MediaID == "" {
		in.MediaLabel = ""
	}
	if l := []rune(in.MediaLabel); len(l) > 120 {
		in.MediaLabel = string(l[:120])
	}
	long := func(n int) func(string) bool { return func(v string) bool { return utf8.RuneCountInString(v) > n } }
	msg := ""
	switch {
	case !slices.Contains([]string{"word", "exact", "any"}, in.Match):
		msg = "jenis filter tidak valid"
	case in.Match != "any" && len(in.Keywords) == 0:
		msg = "isi minimal satu kata kunci"
	case len(in.Keywords) > 30 || slices.ContainsFunc(in.Keywords, long(100)):
		msg = "maksimal 30 kata kunci, masing-masing 100 karakter"
	case len(in.CommentReplies) == 0 && in.DMText == "" && !in.AI:
		msg = "isi balasan komentar, DM, atau keduanya"
	case len(in.CommentReplies) > 20 || slices.ContainsFunc(in.CommentReplies, long(maxReply)):
		msg = "maksimal 20 variasi balasan, masing-masing 1.000 karakter"
	case len(in.DMText) > maxDM:
		msg = "DM terlalu panjang; maksimal sekitar 950 karakter"
	case len(in.MediaID) > 64 || strings.Trim(in.MediaID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "":
		msg = "post tidak valid"
	}
	if msg != "" {
		return in, fail(http.StatusUnprocessableEntity, msg)
	}
	c, err := s.Store.GetChannel(ctx, u.ID, in.ChannelID)
	if err != nil {
		return in, err
	}
	_, rep, ok := s.replier(c.Provider)
	if !ok {
		return in, fail(http.StatusUnprocessableEntity, "platform ini belum mendukung balasan otomatis")
	}
	if in.AI && in.Enabled {
		if _, err := s.writer(ctx, u); err != nil {
			return in, err
		}
	}
	if in.Enabled && !rep.CanReply(c.Scopes) {
		return in, fail(http.StatusUnprocessableEntity, "akun ini belum memberi izin membaca komentar dan mengirim pesan")
	}
	return s.Store.SaveAutoReply(ctx, u.ID, in)
}

func clean(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
