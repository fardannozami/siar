package worker

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fardannozami/siar/internal/ai"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

const (
	maxExamples  = 40
	maxDMs       = 60
	maxCaptions  = 15
	plainPersona = "Ramah, santai, dan singkat, satu kalimat saja. Sapa dengan \"kak\". Paling banyak satu emoji."
)

// Writer menyiapkan layanan AI pengguna. Hasil nil tanpa galat berarti belum diatur.
func Writer(ctx context.Context, st *store.Store, userID string, local bool) (*ai.Client, error) {
	a, err := st.GetAISettings(ctx, userID)
	if errors.Is(err, store.ErrNotFound) || err == nil && a.Model == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := ai.New(a, local)
	if err != nil { // mis. alamat lokal yang tidak diizinkan lagi: sama dengan belum diatur
		return nil, nil
	}
	return c, nil
}

// Learn mempelajari gaya bicara pemilik akun dari balasan komentar, DM, dan
// caption yang ditulisnya serta contoh yang ditempelnya, lalu menyimpannya sebagai persona bawaan.
// step dipanggil dengan keterangan tiap tahap.
func Learn(ctx context.Context, st *store.Store, a *ai.Client, r provider.Replier, t provider.Token, channelID, username string, step func(string)) (store.Persona, error) {
	step("Membaca post dan balasan Anda…")
	p, err := st.GetPersona(ctx, channelID)
	if err != nil {
		return p, err
	}
	media, err := r.RecentMedia(ctx, t)
	if err != nil {
		return p, err
	}
	p.Examples = []store.Exchange{}
	var messages []string
	if v, ok := r.(provider.VoiceSource); ok {
		own, err := v.OwnReplies(ctx, t, username, media)
		if err != nil {
			return p, err
		}
		ids := make([]string, len(own))
		for i, o := range own {
			ids[i] = o.CommentID
		}
		// Balasan yang dikirim Siar bukan tulisan pengguna: jangan sampai AI meniru dirinya sendiri.
		sent, err := st.ReplyStates(ctx, channelID, ids)
		if err != nil {
			return p, err
		}
		for _, o := range own {
			if !sent[o.CommentID].Replied && len(p.Examples) < maxExamples {
				p.Examples = append(p.Examples, store.Exchange{Comment: short(o.Comment), Reply: short(o.Reply)})
			}
		}
	}
	if v, ok := r.(provider.Messenger); ok {
		if messages, err = v.OwnMessages(ctx, t, username); err != nil { // DM hanya pelengkap
			if provider.KindOf(err) == provider.Auth || ctx.Err() != nil {
				return p, err
			}
			slog.Warn("DM tidak terbaca saat mempelajari gaya", "channel", channelID, "err", err)
		}
	}
	auto, err := st.RuleDMs(ctx, channelID)
	if err != nil {
		return p, err
	}
	dms := casual(messages, auto)
	captions := []string{}
	for _, m := range media {
		if c := strings.TrimSpace(m.Caption); c != "" && len(captions) < maxCaptions {
			captions = append(captions, short(c))
		}
	}
	p.DMs, p.Captions, p.Learned = len(dms), len(captions), plainPersona
	if len(p.Examples)+len(p.Pasted)+len(dms)+len(captions) > 0 {
		step("Merangkum gaya bicara Anda…")
		a.OnSwitch(func(from, to string) { step(from + " sedang penuh, mencoba " + to + "…") })
		if p.Learned, err = a.Learn(ctx, p, dms, captions); err != nil {
			return p, err
		}
	}
	if err := st.SaveLearned(ctx, p); err != nil {
		return p, err
	}
	return st.GetPersona(ctx, channelID)
}

// private menandai DM yang mungkin berisi nomor, alamat surel, tautan, atau kode.
var private = regexp.MustCompile(`(?i)\d[\d .-]{3,}\d|\S@\S|https?://|www\.|sandi|password|otp|\bpin\b`)

// casual menyaring DM: yang pribadi, yang dikirim aturan otomatis, dan yang
// berulang tidak dipakai. Hasilnya hanya untuk merangkum gaya, tidak pernah
// disimpan atau dijadikan contoh balasan.
func casual(messages, auto []string) []string {
	out := []string{}
	for _, m := range messages {
		if len(out) == maxDMs {
			break
		}
		if utf8.RuneCountInString(m) > 500 || private.MatchString(m) || slices.Contains(out, m) || slices.ContainsFunc(auto, func(a string) bool { return fromTemplate(m, a) }) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func fromTemplate(text, template string) bool {
	for _, part := range strings.Split(template, "{username}") {
		if !strings.Contains(text, strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

// PersonaFor mengambil persona kanal dan mempelajarinya dulu bila belum pernah.
func PersonaFor(ctx context.Context, st *store.Store, a *ai.Client, r provider.Replier, t provider.Token, channelID, username string) (store.Persona, error) {
	p, err := st.GetPersona(ctx, channelID)
	if err != nil || p.LearnedAt != nil || p.Custom {
		return p, err
	}
	return Learn(ctx, st, a, r, t, channelID, username, func(string) {})
}

func short(s string) string {
	if r := []rune(s); len(r) > 500 {
		return string(r[:500])
	}
	return s
}
