package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fardannozami/siar/internal/ai"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
)

func (s *Server) listDrafts(w http.ResponseWriter, r *http.Request, u store.User) error {
	ds, err := s.Store.ListDrafts(r.Context(), u.ID)
	return list(w, ds, err)
}

func (s *Server) countDrafts(w http.ResponseWriter, r *http.Request, u store.User) error {
	n, err := s.Store.CountDrafts(r.Context(), u.ID)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]int{"count": n})
}

// handled menjelaskan draf yang keburu ditangani, mis. dari tab atau perangkat lain.
func handled(err error) error {
	if errors.Is(err, store.ErrConflict) {
		return fail(http.StatusConflict, "draf ini sudah ditangani; muat ulang halamannya")
	}
	return upstream(err)
}

// sendDraft mengirim teks yang disetujui pengguna. Sengaja tidak tersedia lewat MCP.
func (s *Server) sendDraft(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct {
		ReplyText string `json:"reply_text"`
		DMText    string `json:"dm_text"`
	}
	if err := read(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	d, err := s.Store.GetDraft(ctx, u.ID, r.PathValue("id"))
	if err != nil {
		return handled(err)
	}
	in.ReplyText, in.DMText = strings.TrimSpace(in.ReplyText), strings.TrimSpace(in.DMText)
	if d.Replied {
		in.ReplyText = ""
	}
	if d.DMSent {
		in.DMText = ""
	}
	if in.ReplyText == "" && in.DMText == "" {
		return fail(http.StatusUnprocessableEntity, "tulis balasannya dulu, atau pilih Abaikan")
	}
	if len(in.DMText) > maxDM {
		return fail(http.StatusUnprocessableEntity, "DM terlalu panjang; maksimal sekitar 950 karakter")
	}
	c, rep, token, err := s.replyChannel(ctx, u, d.ChannelID)
	if err != nil {
		return upstream(err)
	}
	p, _ := s.Providers.Get(c.Provider)
	if n := min(maxReply, rep.ReplyLimits().Text); utf8.RuneCountInString(in.ReplyText) > n {
		return fail(http.StatusUnprocessableEntity, fmt.Sprintf("balasan di %s maksimal %d karakter", p.Name(), n))
	}
	if _, dm := rep.(provider.Messenger); !dm && in.DMText != "" {
		return fail(http.StatusUnprocessableEntity, p.Name()+" tidak menyediakan DM untuk aplikasi")
	}
	j, err := s.Store.ClaimDraft(ctx, d.ID, in.ReplyText, in.DMText)
	if err != nil {
		return handled(err)
	}
	if !j.Replied && in.ReplyText != "" { // lewat CommentReplies supaya {username} ikut terisi
		j.ReplyText, j.CommentReplies = "", []string{in.ReplyText}
	}
	j, status, msg := worker.SendReply(ctx, s.Store, rep, token, token.Subject, j, false)
	if status == "failed" { // pasti belum terkirim, jadi kembali menunggu supaya bisa dicoba lagi
		sctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := s.Store.ReopenDraft(sctx, j.ID); err != nil {
			return err
		}
	}
	return reply(w, http.StatusOK, map[string]any{"status": status, "error": msg, "replied": j.Replied, "dm_sent": j.DMSent})
}

// rewriteDraft meminta AI menulis versi lain. Draf lama tetap ada bila AI tidak menulis apa pun.
func (s *Server) rewriteDraft(w http.ResponseWriter, r *http.Request, u store.User) error {
	ctx := r.Context()
	d, err := s.Store.GetDraft(ctx, u.ID, r.PathValue("id"))
	if err != nil {
		return handled(err)
	}
	c, a, rep, t, err := s.voiceChannel(ctx, u, d.ChannelID)
	if err != nil {
		return upstream(err)
	}
	persona, err := worker.PersonaFor(ctx, s.Store, a, rep, t, c.ID, c.Username)
	if err != nil {
		return upstream(err)
	}
	text, reason, err := worker.Compose(ctx, a, rep, persona, ai.Comment{Author: d.Author, Text: d.Comment, Caption: d.Caption, Previous: d.ReplyText})
	if err != nil {
		return upstream(err)
	}
	if text == "" {
		return fail(http.StatusUnprocessableEntity, "AI tidak menulis balasan: "+reason)
	}
	if err := s.Store.RewriteDraft(ctx, d.ID, text); err != nil {
		return handled(err)
	}
	return reply(w, http.StatusOK, map[string]string{"reply_text": text})
}

func (s *Server) dismissDraft(w http.ResponseWriter, r *http.Request, u store.User) error {
	d, err := s.Store.GetDraft(r.Context(), u.ID, r.PathValue("id"))
	if err == nil {
		err = s.Store.DismissDraft(r.Context(), d.ID)
	}
	if err != nil {
		return handled(err)
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}
