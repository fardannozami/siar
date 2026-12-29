package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ReplyDraft adalah balasan tulisan AI yang menunggu persetujuan pengguna.
type ReplyDraft struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	Caption   string    `json:"caption"`
	Author    string    `json:"author"`
	Comment   string    `json:"comment"`
	ReplyText string    `json:"reply_text"`
	DMText    string    `json:"dm_text"`
	Replied   bool      `json:"replied"` // balasannya sudah terkirim, tinggal DM
	DMSent    bool      `json:"dm_sent"`
	Note      string    `json:"note"` // alasan AI melewati, atau sebab pengiriman terakhir gagal
	CreatedAt time.Time `json:"created_at"`
}

const draftCols = `l.id, l.channel_id, l.caption, l.author, l.comment_text, l.reply_text, l.dm_text, l.replied, l.dm_sent, l.error, l.created_at`

const pendingOf = ` FROM auto_reply_log l JOIN channels c ON c.id = l.channel_id
	WHERE c.user_id = $1 AND c.status <> 'disconnected' AND l.status = 'pending'`

func (s *Store) ListDrafts(ctx context.Context, userID string) ([]ReplyDraft, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+draftCols+pendingOf+` ORDER BY l.created_at DESC, l.id LIMIT 100`, userID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ReplyDraft])
}

func (s *Store) CountDrafts(ctx context.Context, userID string) (n int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*)`+pendingOf, userID).Scan(&n)
	return n, err
}

// GetDraft mengembalikan ErrConflict bila draf sudah dikirim, diabaikan, atau kedaluwarsa.
func (s *Store) GetDraft(ctx context.Context, userID, id string) (ReplyDraft, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+draftCols+pendingOf+` AND l.id = $2`, userID, id)
	d, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[ReplyDraft])
	if !errors.Is(err, pgx.ErrNoRows) {
		return d, translate(err)
	}
	var known bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM auto_reply_log l JOIN channels c ON c.id = l.channel_id
		WHERE c.user_id = $1 AND l.id = $2)`, userID, id).Scan(&known); err != nil {
		return d, translate(err)
	}
	if known {
		return d, ErrConflict
	}
	return d, ErrNotFound
}

// ClaimDraft menyimpan teks yang disetujui dan mengunci draf untuk dikirim. Hanya satu
// pemanggil yang berhasil, jadi tombol yang ditekan dua kali tidak mengirim dua kali.
func (s *Store) ClaimDraft(ctx context.Context, id, reply, dm string) (ReplyJob, error) {
	rows, _ := s.db.Query(ctx, `UPDATE auto_reply_log l SET status = 'sending', error = '', updated_at = now(),
			reply_text = CASE WHEN replied THEN reply_text ELSE $2 END, dm_text = CASE WHEN dm_sent THEN dm_text ELSE $3 END
		WHERE id = $1 AND status = 'pending'
		RETURNING l.id, l.comment_id, l.author, l.replied, l.dm_sent, l.attempts, '{}'::text[], l.dm_text, l.ai, l.media_id, l.comment_text, l.reply_text, true`, id, reply, dm)
	return claimed(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[ReplyJob]))
}

// RewriteDraft mengganti isi draf selama belum ditangani.
func (s *Store) RewriteDraft(ctx context.Context, id, reply string) error {
	tag, err := s.db.Exec(ctx, `UPDATE auto_reply_log SET reply_text = $2, error = '', updated_at = now()
		WHERE id = $1 AND status = 'pending' AND NOT replied`, id, reply)
	return affected(tag, err, ErrConflict)
}

func (s *Store) DismissDraft(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `UPDATE auto_reply_log SET status = 'dismissed', error = '', updated_at = now()
		WHERE id = $1 AND status = 'pending'`, id)
	return affected(tag, err, ErrConflict)
}

// ReopenDraft mengembalikan draf yang pasti gagal terkirim. Statusnya diperiksa lagi
// karena balasan langsung bisa menyela di antaranya.
func (s *Store) ReopenDraft(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `UPDATE auto_reply_log SET status = 'pending', updated_at = now() WHERE id = $1 AND status = 'failed'`, id)
	return err
}

// HoldReply menahan balasan sampai disetujui pengguna.
func (s *Store) HoldReply(ctx context.Context, j ReplyJob) error {
	_, err := s.db.Exec(ctx, `UPDATE auto_reply_log SET status = 'pending', reply_text = $2, dm_text = $3, caption = $4, error = $5, updated_at = now()
		WHERE id = $1`, j.ID, j.ReplyText, j.DMText, j.Caption, j.Note)
	return err
}

func claimed(j ReplyJob, err error) (ReplyJob, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrConflict
	}
	return j, translate(err)
}
