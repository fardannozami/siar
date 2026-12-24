package worker

import (
	"context"
	"errors"
	"strings"

	"github.com/fardannozami/siar/internal/ai"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

const (
	maxExamples  = 40
	enoughVoice  = 5 // di bawah ini, caption ikut dipakai sebagai petunjuk gaya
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

// Learn mempelajari gaya bicara pemilik akun dari balasannya sendiri di
// platform dan contoh yang ditempelnya, lalu menyimpannya sebagai persona bawaan.
func Learn(ctx context.Context, st *store.Store, a *ai.Client, r provider.Replier, t provider.Token, channelID, username string) (store.Persona, error) {
	p, err := st.GetPersona(ctx, channelID)
	if err != nil {
		return p, err
	}
	media, err := r.RecentMedia(ctx, t)
	if err != nil {
		return p, err
	}
	p.Examples = []store.Exchange{}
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
	p.Source = "replies"
	var captions []string
	if len(p.Examples)+len(p.Pasted) < enoughVoice {
		for _, m := range media {
			if c := strings.TrimSpace(m.Caption); c != "" && len(captions) < maxCaptions {
				captions = append(captions, short(c))
			}
		}
	}
	switch {
	case len(captions) > 0:
		p.Source = "captions"
	case len(p.Examples)+len(p.Pasted) == 0:
		p.Source = "none"
	}
	p.Learned = plainPersona
	if p.Source != "none" {
		if p.Learned, err = a.Learn(ctx, p, captions); err != nil {
			return p, err
		}
	}
	if err := st.SaveLearned(ctx, p); err != nil {
		return p, err
	}
	return st.GetPersona(ctx, channelID)
}

// PersonaFor mengambil persona kanal dan mempelajarinya dulu bila belum pernah.
func PersonaFor(ctx context.Context, st *store.Store, a *ai.Client, r provider.Replier, t provider.Token, channelID, username string) (store.Persona, error) {
	p, err := st.GetPersona(ctx, channelID)
	if err != nil || p.LearnedAt != nil || p.Custom {
		return p, err
	}
	return Learn(ctx, st, a, r, t, channelID, username)
}

func short(s string) string {
	if r := []rune(s); len(r) > 500 {
		return string(r[:500])
	}
	return s
}
