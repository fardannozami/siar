package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Exchange adalah satu komentar dan balasan asli pemilik akun.
type Exchange struct {
	Comment string `json:"comment"`
	Reply   string `json:"reply"`
}

// Persona adalah gaya bicara AI saat membalas komentar di satu kanal.
type Persona struct {
	ChannelID string     `json:"channel_id"`
	Custom    bool       `json:"custom"` // false = ikuti gaya yang dipelajari
	Persona   string     `json:"persona"`
	Facts     string     `json:"facts"`
	Pasted    []string   `json:"pasted"`
	Learned   string     `json:"learned"`
	Examples  []Exchange `json:"examples"`
	DMs       int        `json:"dms"`      // jumlah DM yang dipelajari; isinya tidak disimpan
	Captions  int        `json:"captions"` // jumlah caption yang dipelajari
	LearnedAt *time.Time `json:"learned_at"`
}

// Voice adalah persona yang berlaku.
func (p Persona) Voice() string {
	if p.Custom {
		return p.Persona
	}
	return p.Learned
}

// GetPersona mengembalikan persona kosong bila kanal belum punya. Pemanggil
// memastikan kanal milik pengguna.
func (s *Store) GetPersona(ctx context.Context, channelID string) (Persona, error) {
	rows, _ := s.db.Query(ctx, `SELECT channel_id, custom, persona, facts, pasted, learned, examples, dms, captions, learned_at
		FROM personas WHERE channel_id = $1`, channelID)
	p, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Persona])
	if errors.Is(err, pgx.ErrNoRows) {
		return Persona{ChannelID: channelID, Pasted: []string{}, Examples: []Exchange{}}, nil
	}
	return p, err
}

// SavePersona menyimpan pilihan pengguna tanpa menyentuh hasil belajar.
func (s *Store) SavePersona(ctx context.Context, p Persona) error {
	_, err := s.db.Exec(ctx, `INSERT INTO personas (channel_id, custom, persona, facts, pasted) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (channel_id) DO UPDATE SET custom = $2, persona = $3, facts = $4, pasted = $5`,
		p.ChannelID, p.Custom, p.Persona, p.Facts, p.Pasted)
	return err
}

// SaveLearned menyimpan hasil belajar tanpa menyentuh pilihan pengguna.
func (s *Store) SaveLearned(ctx context.Context, p Persona) error {
	_, err := s.db.Exec(ctx, `INSERT INTO personas (channel_id, learned, examples, dms, captions, learned_at) VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (channel_id) DO UPDATE SET learned = $2, examples = $3, dms = $4, captions = $5, learned_at = now()`,
		p.ChannelID, p.Learned, p.Examples, p.DMs, p.Captions)
	return err
}

// RuleDMs mengembalikan teks DM otomatis di kanal, supaya tidak dikira tulisan spontan pengguna.
func (s *Store) RuleDMs(ctx context.Context, channelID string) ([]string, error) {
	rows, _ := s.db.Query(ctx, `SELECT dm_text FROM auto_replies WHERE channel_id = $1 AND dm_text <> ''`, channelID)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// AIRepliesToday menghitung komentar yang diserahkan ke AI dalam 24 jam terakhir.
func (s *Store) AIRepliesToday(ctx context.Context, channelID string) (n int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM auto_reply_log WHERE channel_id = $1 AND ai AND created_at > now() - interval '1 day'`, channelID).Scan(&n)
	return n, err
}
