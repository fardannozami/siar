package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Claim adalah satu target yang sedang dipegang worker. LockToken memastikan
// worker yang kehilangan kunci tidak bisa menimpa hasil worker lain.
type Claim struct {
	TargetID  string
	LockToken string
	PostID    string
	ChannelID string
	Provider  string
	AccountID string
	Content   string
	Settings  json.RawMessage
	State     json.RawMessage
	Attempts  int
	StartedAt time.Time
}

// Claim mengambil pekerjaan jatuh tempo, termasuk milik worker yang mati
// (locked_until terlewat).
func (s *Store) Claim(ctx context.Context, n int, lease time.Duration) ([]Claim, error) {
	rows, _ := s.db.Query(ctx, `
		WITH due AS (
			SELECT id FROM post_targets
			WHERE status IN ('scheduled', 'publishing') AND next_run_at <= now()
			  AND (locked_until IS NULL OR locked_until < now())
			ORDER BY next_run_at LIMIT $1 FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE post_targets t SET status = 'publishing', lock_token = gen_random_uuid(),
				locked_until = now() + make_interval(secs => $2), started_at = COALESCE(started_at, now())
			FROM due WHERE t.id = due.id RETURNING t.*
		)
		SELECT t.id, t.lock_token, t.post_id, t.channel_id, c.provider, c.external_id,
			COALESCE(t.content, p.content), t.settings, t.state, t.attempts, t.started_at
		FROM claimed t JOIN posts p ON p.id = t.post_id JOIN channels c ON c.id = t.channel_id`, n, lease.Seconds())
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Claim])
}

func (s *Store) PostMedia(ctx context.Context, postID string) ([]Media, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+mediaCols+` FROM post_media pm JOIN media m ON m.id = pm.media_id
		WHERE pm.post_id = $1 ORDER BY pm.position`, postID)
	return pgx.CollectRows(rows, scanMedia)
}

func (s *Store) Heartbeat(ctx context.Context, c Claim, lease time.Duration) error {
	tag, err := s.db.Exec(ctx, `UPDATE post_targets SET locked_until = now() + make_interval(secs => $3)
		WHERE id = $1 AND lock_token = $2`, c.TargetID, c.LockToken, lease.Seconds())
	return affected(tag, err, ErrLostLock)
}

func (s *Store) SaveState(ctx context.Context, c Claim, state map[string]string) error {
	tag, err := s.db.Exec(ctx, `UPDATE post_targets SET state = $3 WHERE id = $1 AND lock_token = $2`, c.TargetID, c.LockToken, state)
	return affected(tag, err, ErrLostLock)
}

// Requeue mengembalikan pekerjaan yang belum selesai ke antrean.
func (s *Store) Requeue(ctx context.Context, c Claim, state map[string]string, wait time.Duration, attempts int, msg string) error {
	tag, err := s.db.Exec(ctx, `UPDATE post_targets SET state = $3, attempts = $4, error = $5,
		next_run_at = now() + make_interval(secs => $6), lock_token = NULL, locked_until = NULL
		WHERE id = $1 AND lock_token = $2`, c.TargetID, c.LockToken, state, attempts, msg, wait.Seconds())
	return affected(tag, err, ErrLostLock)
}

type Outcome struct{ Status, ExternalID, URL, Error string }

func (s *Store) Finish(ctx context.Context, c Claim, state map[string]string, o Outcome) error {
	tag, err := s.db.Exec(ctx, `UPDATE post_targets SET status = $3, state = $4, external_id = $5, url = $6, error = $7,
		next_run_at = NULL, lock_token = NULL, locked_until = NULL,
		published_at = CASE WHEN $3::text = 'published' THEN now() END
		WHERE id = $1 AND lock_token = $2`, c.TargetID, c.LockToken, o.Status, state, o.ExternalID, o.URL, o.Error)
	return affected(tag, err, ErrLostLock)
}
