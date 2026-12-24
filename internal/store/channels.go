package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fardannozami/siar/internal/provider"
)

type Channel struct {
	ID        string     `json:"id"`
	Provider  string     `json:"provider"`
	Name      string     `json:"name"`
	Username  string     `json:"username"`
	AvatarURL string     `json:"avatar_url"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"token_expires_at"`
	Scopes    string     `json:"-"`
	AccountID string     `json:"-"` // ID akun di platform
	// Balasan otomatis: kapan komentar terakhir diperiksa dan masalahnya bila ada.
	ReplyCheckedAt *time.Time `json:"reply_checked_at"`
	ReplyError     string     `json:"reply_error"`
	Replies        string     `json:"replies,omitempty" db:"-"` // "ready" | "needs_permission"; diisi lapisan API
	Metrics        string     `json:"metrics,omitempty" db:"-"` // sama seperti Replies
	DM             bool       `json:"dm" db:"-"`                // bisa mengirim DM ke penulis komentar
	ReplyMax       int        `json:"reply_max,omitempty" db:"-"`
}

const channelCols = `id, provider, name, username, avatar_url, status, token_expires_at, scopes, external_id, reply_checked_at, reply_error`

func (s *Store) ListChannels(ctx context.Context, userID string) ([]Channel, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+channelCols+` FROM channels
		WHERE user_id = $1 AND status <> 'disconnected' ORDER BY created_at`, userID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Channel])
}

func (s *Store) GetChannel(ctx context.Context, userID, id string) (Channel, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+channelCols+` FROM channels
		WHERE user_id = $1 AND id = $2 AND status <> 'disconnected'`, userID, id)
	c, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Channel])
	return c, translate(err)
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Store) UpsertChannels(ctx context.Context, userID, providerID string, t provider.Token, accounts []provider.Account) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		for _, a := range accounts {
			if _, err := tx.Exec(ctx, `INSERT INTO channels
				(user_id, provider, external_id, name, username, avatar_url, access_token, refresh_token, token_expires_at, scopes, scoped_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
				ON CONFLICT (user_id, provider, external_id) DO UPDATE SET
				name = excluded.name, username = excluded.username, avatar_url = excluded.avatar_url,
				access_token = excluded.access_token, refresh_token = excluded.refresh_token,
				token_expires_at = excluded.token_expires_at, token_updated_at = now(), status = 'active',
				scopes = excluded.scopes, scoped_id = excluded.scoped_id, reply_error = ''`,
				userID, providerID, a.ExternalID, a.Name, a.Username, a.AvatarURL,
				s.box.Seal(t.Access), s.box.Seal(t.Refresh), nullTime(t.ExpiresAt), t.Scopes, t.Subject); err != nil {
				return err
			}
		}
		return nil
	})
}

const failScheduled = `UPDATE post_targets SET status = 'failed', error = 'Kanal diputus sebelum post terbit', next_run_at = NULL
	WHERE status = 'scheduled' AND channel_id = `

// Disconnect menghapus token tetapi menyimpan riwayat post.
func (s *Store) Disconnect(ctx context.Context, userID, id string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE channels SET status = 'disconnected', access_token = NULL, refresh_token = NULL
			WHERE id = $1 AND user_id = $2 AND status <> 'disconnected'`, id, userID)
		if err := affected(tag, err, ErrNotFound); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, failScheduled+`$1`, id)
		return err
	})
}

func (s *Store) MarkNeedsReconnect(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `UPDATE channels SET status = 'needs_reconnect' WHERE id = $1 AND status = 'active'`, id)
	return err
}

// FreshToken mengembalikan token yang masih berlaku dan memperbaruinya bila
// perlu. Baris dikunci selama pembaruan karena refresh token TikTok berotasi:
// dua pembaruan bersamaan akan merusak sesi.
func (s *Store) FreshToken(ctx context.Context, channelID string, p provider.Provider, force bool) (provider.Token, error) {
	var t provider.Token
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var access, refresh []byte
		var exp *time.Time
		var status string
		err := tx.QueryRow(ctx, `SELECT access_token, refresh_token, token_expires_at, external_id, status
			FROM channels WHERE id = $1 FOR UPDATE`, channelID).Scan(&access, &refresh, &exp, &t.Subject, &status)
		if err != nil {
			return translate(err)
		}
		if status != "active" {
			return authError("Kanal perlu dihubungkan ulang")
		}
		if t.Access, err = s.box.Open(access); err != nil {
			return authError(err.Error())
		}
		if t.Refresh, err = s.box.Open(refresh); err != nil {
			return authError(err.Error())
		}
		if exp != nil {
			t.ExpiresAt = *exp
		}
		if !force && (exp == nil || time.Until(*exp) >= p.RefreshBefore()) {
			return nil
		}
		expired := exp != nil && time.Until(*exp) < time.Minute
		// Meta memperbarui memakai access token itu sendiri; platform lain butuh refresh token.
		selfRefresh := p.ID() == "instagram" || p.ID() == "threads"
		if t.Refresh == "" && !selfRefresh {
			if expired {
				return authError("Izin akun sudah kedaluwarsa; hubungkan ulang kanal")
			}
			return nil
		}
		n, err := p.Refresh(ctx, t)
		if err != nil {
			if !expired && !force {
				return nil // token lama masih bisa dipakai
			}
			return err
		}
		if n.Refresh == "" {
			n.Refresh = t.Refresh
		}
		n.Subject = t.Subject
		t = n
		_, err = tx.Exec(ctx, `UPDATE channels SET access_token = $2, refresh_token = $3, token_expires_at = $4, token_updated_at = now() WHERE id = $1`,
			channelID, s.box.Seal(n.Access), s.box.Seal(n.Refresh), nullTime(n.ExpiresAt))
		return err
	})
	return t, err
}

func authError(msg string) error { return &provider.Error{Kind: provider.Auth, Msg: msg} }

type RefreshCandidate struct {
	ID, Provider string
	ExpiresAt    *time.Time
	UpdatedAt    time.Time
}

func (s *Store) RefreshCandidates(ctx context.Context) ([]RefreshCandidate, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, provider, token_expires_at, token_updated_at FROM channels
		WHERE status = 'active' AND token_updated_at < now() - interval '25 hours'`)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RefreshCandidate])
}
