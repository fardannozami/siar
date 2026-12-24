package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountMatch = `provider = $1 AND $2 <> '' AND (external_id = $2 OR scoped_id = $2)`

// DisconnectAccount memutus semua kanal milik akun platform ini.
func (s *Store) DisconnectAccount(ctx context.Context, providerID, account string) (n int, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `UPDATE channels SET status = 'disconnected', access_token = NULL, refresh_token = NULL
			WHERE `+accountMatch+` AND status <> 'disconnected' RETURNING id`, providerID, account)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		n = len(ids)
		_, err = tx.Exec(ctx, failScheduled+`ANY($1)`, ids)
		return err
	})
	return n, err
}

// DeleteAccountData menghapus kanal milik akun platform ini beserta token, aturan,
// riwayat balasan, persona, dan post yang hanya ditujukan ke sana. code menjadi buktinya.
func (s *Store) DeleteAccountData(ctx context.Context, providerID, account, code string) (n int, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM posts p
			WHERE EXISTS (SELECT 1 FROM post_targets t WHERE t.post_id = p.id AND t.channel_id IN (SELECT id FROM channels WHERE `+accountMatch+`))
			  AND NOT EXISTS (SELECT 1 FROM post_targets t WHERE t.post_id = p.id AND t.channel_id NOT IN (SELECT id FROM channels WHERE `+accountMatch+`))`,
			providerID, account); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM channels WHERE `+accountMatch, providerID, account)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		_, err = tx.Exec(ctx, `INSERT INTO deletion_requests (code, found) VALUES ($1, $2)`, code, n > 0)
		return err
	})
	return n, err
}

type DeletionRequest struct {
	Found bool
	At    time.Time
}

func (s *Store) GetDeletionRequest(ctx context.Context, code string) (d DeletionRequest, err error) {
	err = s.db.QueryRow(ctx, `SELECT found, created_at FROM deletion_requests WHERE code = $1`, code).Scan(&d.Found, &d.At)
	return d, translate(err)
}
