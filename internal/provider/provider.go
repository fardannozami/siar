// Package provider berisi integrasi OAuth dan publikasi ke tiap platform.
//
// Publikasi berjalan sebagai state machine: worker memanggil Step berulang kali,
// dan Job.State disimpan ke database di antaranya. Dengan begitu proses yang
// lama (transcoding, upload) tidak menahan worker dan aman terhadap crash.
package provider

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type Token struct {
	Access    string
	Refresh   string
	ExpiresAt time.Time // nol = tidak diketahui
	Subject   string    // ID akun bila ikut dikembalikan saat penukaran token
	Scopes    string    // izin yang diberikan, dipisah koma; hanya dari Exchange
}

type Account struct{ ExternalID, Name, Username, AvatarURL string }

type Media struct {
	ID            string
	Path          string // lokasi file lokal
	URL           string // URL publik bertanda tangan
	MIME          string
	Size          int64
	Width, Height int
	Duration      time.Duration
}

func (m Media) IsVideo() bool { return strings.HasPrefix(m.MIME, "video/") }

type Post struct {
	Content  string
	Media    []Media
	Settings json.RawMessage
}

// stateCommitting menandai bahwa panggilan yang tidak bisa dibatalkan mungkin
// sudah sampai ke platform. Selama tanda ini ada, kegagalan tidak boleh
// dianggap "pasti belum terbit".
const stateCommitting = "committing"

type Job struct {
	Token     Token
	AccountID string
	Post      Post
	State     map[string]string
	SaveFunc  func(context.Context, map[string]string) error
}

func (j *Job) Save(ctx context.Context) error { return j.SaveFunc(ctx, j.State) }

func (j *Job) Committing() bool { return j.State[stateCommitting] != "" }

// begin mencatat niat publikasi SEBELUM request dikirim.
func (j *Job) begin(ctx context.Context) error {
	j.State[stateCommitting] = "1"
	err := j.Save(ctx)
	if err != nil { // request belum dikirim
		j.rollback()
	}
	return err
}

func (j *Job) rollback() { delete(j.State, stateCommitting) }

type Result struct {
	Done       bool
	ExternalID string
	URL        string
	Wait       time.Duration // bila belum selesai, jeda sebelum Step berikutnya
}

type Provider interface {
	ID() string
	Name() string
	AuthURL(state string) string
	Exchange(ctx context.Context, code string) (Token, error)
	// Refresh memperbarui token. Hasil dengan Refresh kosong berarti refresh token lama tetap dipakai.
	Refresh(ctx context.Context, t Token) (Token, error)
	// RefreshBefore adalah sisa umur token yang memicu pembaruan.
	RefreshBefore() time.Duration
	Accounts(ctx context.Context, t Token) ([]Account, error)
	// Validate mengembalikan daftar masalah yang bisa dibaca pengguna.
	Validate(p Post) []string
	Step(ctx context.Context, j *Job) (Result, error)
}

// Revoker dimiliki platform yang izinnya bisa dicabut dari sisi aplikasi.
type Revoker interface {
	Revoke(ctx context.Context, t Token) error
}

type Registry struct {
	order []string
	m     map[string]Provider
}

func NewRegistry(ps ...Provider) *Registry {
	r := &Registry{m: map[string]Provider{}}
	for _, p := range ps {
		r.order = append(r.order, p.ID())
		r.m[p.ID()] = p
	}
	return r
}

func (r *Registry) Get(id string) (Provider, bool) { p, ok := r.m[id]; return p, ok }

func (r *Registry) IDs() []string { return r.order }

func settings[T any](p Post) (T, error) {
	var v T
	if len(p.Settings) == 0 {
		return v, nil
	}
	err := json.Unmarshal(p.Settings, &v)
	return v, err
}
