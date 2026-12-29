package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// AutoReply adalah aturan balasan otomatis untuk komentar di satu kanal.
type AutoReply struct {
	ID             string    `json:"id"`
	ChannelID      string    `json:"channel_id"`
	Match          string    `json:"match"` // word | exact | any
	Keywords       []string  `json:"keywords"`
	MediaID        string    `json:"media_id"` // kosong = semua post
	MediaLabel     string    `json:"media_label"`
	CommentReplies []string  `json:"comment_replies"`
	DMText         string    `json:"dm_text"`
	AI             bool      `json:"ai"`        // balasan komentar ditulis AI, bukan dari comment_replies
	AutoSend       bool      `json:"auto_send"` // balasan AI langsung dikirim tanpa persetujuan
	Enabled        bool      `json:"enabled"`
	ActiveSince    time.Time `json:"active_since"`
}

const ruleCols = `r.id, r.channel_id, r.match, r.keywords, r.media_id, r.media_label, r.comment_replies, r.dm_text, r.ai, r.auto_send, r.enabled, r.active_since`

func (s *Store) ListAutoReplies(ctx context.Context, userID string) ([]AutoReply, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+ruleCols+` FROM auto_replies r JOIN channels c ON c.id = r.channel_id
		WHERE r.user_id = $1 AND c.status <> 'disconnected' ORDER BY r.created_at`, userID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AutoReply])
}

// SaveAutoReply membuat (id kosong) atau mengubah aturan. Tiap penyimpanan
// menggeser active_since agar komentar lama tidak tiba-tiba dibalas.
func (s *Store) SaveAutoReply(ctx context.Context, userID string, r AutoReply) (AutoReply, error) {
	q := `INSERT INTO auto_replies AS r (user_id, channel_id, match, keywords, media_id, media_label, comment_replies, dm_text, enabled, ai, auto_send)
		SELECT $1, id, $3, $4, $5, $6, $7, $8, $9, $10, $11 FROM channels WHERE id = $2 AND user_id = $1 AND status <> 'disconnected'`
	args := []any{userID, r.ChannelID, r.Match, r.Keywords, r.MediaID, r.MediaLabel, r.CommentReplies, r.DMText, r.Enabled, r.AI, r.AutoSend}
	if r.ID != "" {
		q = `UPDATE auto_replies r SET channel_id = c.id, match = $3, keywords = $4, media_id = $5, media_label = $6,
			comment_replies = $7, dm_text = $8, enabled = $9, ai = $10, auto_send = $11, active_since = date_trunc('second', now())
			FROM channels c WHERE c.id = $2 AND c.user_id = $1 AND c.status <> 'disconnected' AND r.user_id = $1 AND r.id = $12`
		args = append(args, r.ID)
	}
	rows, _ := s.db.Query(ctx, q+` RETURNING `+ruleCols, args...)
	out, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[AutoReply])
	return out, translate(err)
}

func (s *Store) DeleteAutoReply(ctx context.Context, userID, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM auto_replies WHERE id = $1 AND user_id = $2`, id, userID)
	return affected(tag, err, ErrNotFound)
}

type ReplyLog struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	Author    string    `json:"author"`
	Comment   string    `json:"comment"`
	ReplyText string    `json:"reply_text"`
	AI        bool      `json:"ai"`
	Status    string    `json:"status"`
	Replied   bool      `json:"replied"`
	DMSent    bool      `json:"dm_sent"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
}

// ListReplyLog tidak memuat draf yang masih menunggu; lihat ListDrafts.
func (s *Store) ListReplyLog(ctx context.Context, userID string) ([]ReplyLog, error) {
	rows, _ := s.db.Query(ctx, `SELECT l.id, l.channel_id, l.author, l.comment_text, l.reply_text, l.ai, l.status, l.replied, l.dm_sent, l.error, l.created_at
		FROM auto_reply_log l JOIN channels c ON c.id = l.channel_id
		WHERE c.user_id = $1 AND l.status <> 'pending' ORDER BY l.created_at DESC LIMIT 50`, userID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ReplyLog])
}

// ---- dipakai worker ----

// ReplyChannel adalah kanal aktif yang punya minimal satu aturan menyala.
type ReplyChannel struct {
	ID, UserID, Provider, AccountID, Username string
	Rules                                     []AutoReply `db:"-"`
}

func (s *Store) ReplyChannels(ctx context.Context) ([]ReplyChannel, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, user_id, provider, external_id, username FROM channels c WHERE status = 'active'
		AND EXISTS (SELECT 1 FROM auto_replies r WHERE r.channel_id = c.id AND r.enabled) ORDER BY created_at`)
	cs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ReplyChannel])
	if err != nil {
		return nil, err
	}
	for i := range cs {
		// Aturan untuk post tertentu didahulukan dari aturan umum.
		rows, _ := s.db.Query(ctx, `SELECT `+ruleCols+` FROM auto_replies r WHERE r.channel_id = $1 AND r.enabled
			ORDER BY r.media_id = '', r.match = 'any', r.created_at`, cs[i].ID)
		if cs[i].Rules, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AutoReply]); err != nil {
			return nil, err
		}
	}
	return cs, nil
}

// ReplyJob adalah satu komentar yang sudah diklaim untuk dibalas.
type ReplyJob struct {
	ID, CommentID, Author string
	Replied, DMSent       bool
	Attempts              int
	CommentReplies        []string
	DMText                string
	AI                    bool
	MediaID, Comment      string
	ReplyText             string // sudah pernah ditulis; dipakai lagi saat mengulang
	AutoSend              bool   // false = balasan AI menunggu persetujuan
	Caption               string `db:"-"`
	Note                  string `db:"-"` // alasan AI melewati komentar yang DM-nya tetap ditawarkan
}

const jobCols = `l.id, l.comment_id, l.author, l.replied, l.dm_sent, l.attempts, r.comment_replies, r.dm_text, l.ai, l.media_id, l.comment_text, l.reply_text, r.auto_send`

// ClaimComment mencatat komentar sebelum dibalas. ErrNotFound berarti komentar
// sudah ditangani, atau orang yang sama sudah dibalas aturan ini di post itu.
func (s *Store) ClaimComment(ctx context.Context, r AutoReply, mediaID, commentID, author, text string) (ReplyJob, error) {
	rows, _ := s.db.Query(ctx, `WITH l AS (
			INSERT INTO auto_reply_log (rule_id, channel_id, media_id, comment_id, author, comment_text, ai)
			SELECT r.id, r.channel_id, $2, $3, $4, $5, r.ai FROM auto_replies r WHERE r.id = $1 AND r.enabled AND ($4 = '' OR NOT EXISTS (
				SELECT 1 FROM auto_reply_log p WHERE p.rule_id = $1 AND p.media_id = $2 AND p.author = $4))
			ON CONFLICT (channel_id, comment_id) DO NOTHING RETURNING *
		) SELECT `+jobCols+` FROM l JOIN auto_replies r ON r.id = l.rule_id`, r.ID, mediaID, commentID, author, text)
	j, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[ReplyJob])
	return j, translate(err)
}

// ClaimReplyRetries mengambil balasan yang ditolak sementara oleh platform.
func (s *Store) ClaimReplyRetries(ctx context.Context, channelID string, limit int) ([]ReplyJob, error) {
	rows, _ := s.db.Query(ctx, `WITH l AS (
			UPDATE auto_reply_log SET status = 'sending', updated_at = now() WHERE id IN (
				SELECT l.id FROM auto_reply_log l JOIN auto_replies r ON r.id = l.rule_id AND r.enabled
				WHERE l.channel_id = $1 AND l.status = 'retry' AND l.updated_at < now() - make_interval(mins => l.attempts)
				ORDER BY l.created_at LIMIT $2 FOR UPDATE OF l SKIP LOCKED)
			RETURNING *
		) SELECT `+jobCols+` FROM l JOIN auto_replies r ON r.id = l.rule_id`, channelID, limit)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ReplyJob])
}

// ExpireReplies menandai balasan yang prosesnya mati saat mengirim. Tidak diulang:
// balasannya mungkin sudah terkirim. Draf yang terlalu lama menunggu ikut ditutup.
func (s *Store) ExpireReplies(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `UPDATE auto_reply_log SET status = 'uncertain', error = 'Proses terhenti saat mengirim balasan', updated_at = now()
		WHERE status = 'sending' AND updated_at < now() - interval '10 minutes'`)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE auto_reply_log SET status = 'expired', error = '', updated_at = now()
		WHERE status = 'pending' AND created_at < now() - interval '7 days'`)
	return err
}

// ReplyState adalah hasil penanganan satu komentar.
type ReplyState struct {
	CommentID, Status string
	Replied, DMSent   bool
}

func (s *Store) ReplyStates(ctx context.Context, channelID string, commentIDs []string) (map[string]ReplyState, error) {
	rows, _ := s.db.Query(ctx, `SELECT comment_id, status, replied, dm_sent FROM auto_reply_log
		WHERE channel_id = $1 AND comment_id = ANY($2)`, channelID, commentIDs)
	ls, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ReplyState])
	out := make(map[string]ReplyState, len(ls))
	for _, l := range ls {
		out[l.CommentID] = l
	}
	return out, err
}

// ClaimDirectReply mencatat balasan yang ditulis langsung, bukan oleh aturan.
// ErrConflict berarti bagian yang diminta sudah, sedang, atau mungkin sudah terkirim.
func (s *Store) ClaimDirectReply(ctx context.Context, channelID, mediaID, commentID, author, text string, reply, dm bool) (ReplyJob, error) {
	rows, _ := s.db.Query(ctx, `INSERT INTO auto_reply_log AS l (channel_id, media_id, comment_id, author, comment_text)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (channel_id, comment_id) DO UPDATE SET status = 'sending', error = '', updated_at = now(),
			reply_text = CASE WHEN l.replied THEN l.reply_text ELSE '' END, ai = l.ai AND l.replied
			WHERE l.status NOT IN ('sending', 'uncertain') AND NOT (l.replied AND $6) AND NOT (l.dm_sent AND $7)
		RETURNING l.id, l.comment_id, l.author, l.replied, l.dm_sent, l.attempts, '{}'::text[], ''::text, false, l.media_id, l.comment_text, l.reply_text, true`,
		channelID, mediaID, commentID, author, text, reply, dm)
	return claimed(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[ReplyJob]))
}

func (s *Store) SaveReply(ctx context.Context, j ReplyJob, status, msg string) error {
	_, err := s.db.Exec(ctx, `UPDATE auto_reply_log SET status = $2, replied = $3, dm_sent = $4, attempts = $5, error = $6, reply_text = $7, updated_at = now()
		WHERE id = $1`, j.ID, status, j.Replied, j.DMSent, j.Attempts, msg, j.ReplyText)
	return err
}

func (s *Store) MarkReplyCheck(ctx context.Context, channelID, msg string) error {
	_, err := s.db.Exec(ctx, `UPDATE channels SET reply_checked_at = now(), reply_error = $2 WHERE id = $1`, channelID, msg)
	return err
}
