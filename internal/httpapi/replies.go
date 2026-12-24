package httpapi

import (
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

// channelMedia menampilkan post terbaru di platform untuk dipilih di aturan.
func (s *Server) channelMedia(w http.ResponseWriter, r *http.Request, u store.User) error {
	c, err := s.Store.GetChannel(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	p, rep, ok := s.replier(c.Provider)
	if !ok {
		return fail(http.StatusBadRequest, "platform ini belum mendukung balasan otomatis")
	}
	token, err := s.Store.FreshToken(r.Context(), c.ID, p, false)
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
	in.Keywords, in.CommentReplies = clean(in.Keywords), clean(in.CommentReplies)
	in.DMText = strings.TrimSpace(in.DMText)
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
	case len(in.CommentReplies) == 0 && in.DMText == "":
		msg = "isi balasan komentar, DM, atau keduanya"
	case len(in.CommentReplies) > 20 || slices.ContainsFunc(in.CommentReplies, long(1000)):
		msg = "maksimal 20 variasi balasan, masing-masing 1.000 karakter"
	case len(in.DMText) > 950: // Instagram menghitung 1.000 byte setelah {username} terisi
		msg = "DM terlalu panjang; maksimal sekitar 950 karakter"
	case len(in.MediaID) > 64 || strings.Trim(in.MediaID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "":
		msg = "post tidak valid"
	}
	if msg != "" {
		return fail(http.StatusUnprocessableEntity, msg)
	}
	c, err := s.Store.GetChannel(r.Context(), u.ID, in.ChannelID)
	if err != nil {
		return err
	}
	_, rep, ok := s.replier(c.Provider)
	if !ok {
		return fail(http.StatusUnprocessableEntity, "platform ini belum mendukung balasan otomatis")
	}
	if in.Enabled && !rep.CanReply(c.Scopes) {
		return fail(http.StatusUnprocessableEntity, "akun ini belum memberi izin membaca komentar dan mengirim pesan")
	}
	out, err := s.Store.SaveAutoReply(r.Context(), u.ID, in)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, out)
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
