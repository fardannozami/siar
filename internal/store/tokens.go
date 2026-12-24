package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fardannozami/siar/internal/secret"
)

// APIToken memberi asisten AI akses lewat MCP. Hanya hash-nya yang disimpan.
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (s *Store) CreateAPIToken(ctx context.Context, userID, name, token string) (APIToken, error) {
	rows, _ := s.db.Query(ctx, `INSERT INTO api_tokens (user_id, name, token_hash) VALUES ($1, $2, $3)
		RETURNING id, name, created_at, last_used_at`, userID, name, secret.Hash(token))
	t, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[APIToken])
	return t, translate(err)
}

func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, name, created_at, last_used_at FROM api_tokens WHERE user_id = $1 ORDER BY created_at`, userID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[APIToken])
}

func (s *Store) DeleteAPIToken(ctx context.Context, userID, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM api_tokens WHERE id = $1 AND user_id = $2`, id, userID)
	return affected(tag, err, ErrNotFound)
}

func (s *Store) UserByAPIToken(ctx context.Context, token string) (u User, err error) {
	err = s.db.QueryRow(ctx, `UPDATE api_tokens t SET last_used_at = now() FROM users u
		WHERE u.id = t.user_id AND t.token_hash = $1 RETURNING u.id, u.email, u.name`, secret.Hash(token)).Scan(&u.ID, &u.Email, &u.Name)
	return u, translate(err)
}
