// Package store adalah satu-satunya tempat yang berbicara dengan PostgreSQL.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fardannozami/siar/internal/secret"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrNotFound = errors.New("data tidak ditemukan")
	ErrConflict = errors.New("data sedang dipakai atau sudah ada")
	ErrLocked   = errors.New("post sudah diproses dan tidak bisa diubah")
	ErrLostLock = errors.New("kunci pekerjaan hilang")
)

type Store struct {
	db  *pgxpool.Pool
	box *secret.Box
}

func Open(ctx context.Context, url string, box *secret.Box) (*Store, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	s := &Store{db, box}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrasi database: %w", err)
	}
	return s, nil
}

func (s *Store) Close()                         { s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.Ping(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Cegah dua proses bermigrasi bersamaan.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7241001)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		files, err := fs.Glob(migrations, "migrations/*.sql")
		if err != nil {
			return err
		}
		for _, f := range files {
			tag, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1) ON CONFLICT DO NOTHING`, f)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			sql, err := migrations.ReadFile(f)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("%s: %w", f, err)
			}
		}
		return nil
	})
}

// translate mengubah error pgx umum menjadi error domain.
func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pg.Code {
		case "23505", "23503", "23001": // unique, foreign key, restrict
			return ErrConflict
		case "22P02": // UUID tidak valid
			return ErrNotFound
		}
	}
	return err
}

func affected(tag pgconn.CommandTag, err error, none error) error {
	if err != nil {
		return translate(err)
	}
	if tag.RowsAffected() == 0 {
		return none
	}
	return nil
}

// ---- pengguna & sesi ----

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func (s *Store) HasUsers(ctx context.Context) (ok bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&ok)
	return
}

// CreateUser dengan onlyFirst hanya berhasil bila belum ada pengguna sama sekali.
// NewUser punya kata sandi, akun Google, atau keduanya.
type NewUser struct{ Email, Name, PasswordHash, GoogleID string }

func (s *Store) CreateUser(ctx context.Context, n NewUser, onlyFirst bool) (u User, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7241002)`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO users (email, name, password_hash, google_id)
			SELECT $1, $2, $3, NULLIF($5, '') WHERE NOT $4 OR NOT EXISTS (SELECT 1 FROM users)
			RETURNING id, email, name`, n.Email, n.Name, n.PasswordHash, onlyFirst, n.GoogleID).Scan(&u.ID, &u.Email, &u.Name)
	})
	return u, translate(err)
}

func (s *Store) UserByEmail(ctx context.Context, email string) (u User, hash string, err error) {
	err = s.db.QueryRow(ctx, `SELECT id, email, name, password_hash FROM users WHERE email = $1`, email).Scan(&u.ID, &u.Email, &u.Name, &hash)
	return u, hash, translate(err)
}

func (s *Store) UserByGoogle(ctx context.Context, googleID string) (u User, err error) {
	err = s.db.QueryRow(ctx, `SELECT id, email, name FROM users WHERE google_id = $1`, googleID).Scan(&u.ID, &u.Email, &u.Name)
	return u, translate(err)
}

// Logins melaporkan cara masuk yang dimiliki pengguna.
func (s *Store) Logins(ctx context.Context, userID string) (password, google bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT password_hash <> '', google_id IS NOT NULL FROM users WHERE id = $1`, userID).Scan(&password, &google)
	return password, google, translate(err)
}

func (s *Store) LinkGoogle(ctx context.Context, userID, googleID string) error {
	tag, err := s.db.Exec(ctx, `UPDATE users SET google_id = $2 WHERE id = $1`, userID, googleID)
	return affected(tag, err, ErrNotFound)
}

// UnlinkGoogle menolak bila Google satu-satunya cara masuk.
func (s *Store) UnlinkGoogle(ctx context.Context, userID string) error {
	tag, err := s.db.Exec(ctx, `UPDATE users SET google_id = NULL WHERE id = $1 AND password_hash <> ''`, userID)
	return affected(tag, err, ErrConflict)
}

// SessionYounger melaporkan apakah sesi ini dibuat dalam rentang age terakhir.
func (s *Store) SessionYounger(ctx context.Context, token string, ttl, age time.Duration) (ok bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT expires_at > $2 FROM sessions WHERE token_hash = $1`, secret.Hash(token), time.Now().Add(ttl-age)).Scan(&ok)
	return ok, translate(err)
}

func (s *Store) CreateSession(ctx context.Context, token, userID string, ttl time.Duration) error {
	_, err := s.db.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, secret.Hash(token), userID, time.Now().Add(ttl))
	return err
}

func (s *Store) UserBySession(ctx context.Context, token string) (u User, err error) {
	err = s.db.QueryRow(ctx, `SELECT u.id, u.email, u.name FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, secret.Hash(token)).Scan(&u.ID, &u.Email, &u.Name)
	return u, translate(err)
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, secret.Hash(token))
	return err
}

func (s *Store) OtherSessions(ctx context.Context, userID, token string) (n int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE user_id = $1 AND token_hash <> $2 AND expires_at > now()`, userID, secret.Hash(token)).Scan(&n)
	return
}

// DeleteOtherSessions menyisakan sesi token, tetapi dengan token baru next.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID, token, next string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return rotateSession(ctx, tx, userID, token, next) })
}

// rotateSession mengganti token sesi ini karena cookie yang dicuri isinya sama dengan
// milik pemiliknya. Masa berlakunya tetap, supaya sesi lama tidak dianggap baru masuk.
func rotateSession(ctx context.Context, tx pgx.Tx, userID, token, next string) error {
	tag, err := tx.Exec(ctx, `UPDATE sessions SET token_hash = $3 WHERE user_id = $1 AND token_hash = $2`, userID, secret.Hash(token), secret.Hash(next))
	if err := affected(tag, err, ErrNotFound); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2`, userID, secret.Hash(next))
	return err
}

// ChangePassword mengganti hash lama dan mematikan semua token sesi kecuali next sekaligus.
func (s *Store) ChangePassword(ctx context.Context, userID, old, hash, token, next string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $3 WHERE id = $1 AND password_hash = $2`, userID, old, hash)
		if err := affected(tag, err, ErrConflict); err != nil {
			return err
		}
		return rotateSession(ctx, tx, userID, token, next)
	})
}

// OnlyUser melaporkan apakah userID satu-satunya pengguna di server.
func (s *Store) OnlyUser(ctx context.Context, userID string) (only bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users WHERE id <> $1)`, userID).Scan(&only)
	return
}

// DeleteUser menghapus pengguna beserta semua datanya dan mengembalikan berkas
// media yang harus dihapus dari disk. Ditolak bila ada post yang sedang diterbitkan.
func (s *Store) DeleteUser(ctx context.Context, userID string) (files []string, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Kunci semua target supaya worker tidak mulai menerbitkannya di tengah penghapusan.
		rows, _ := tx.Query(ctx, `SELECT t.status FROM post_targets t JOIN posts p ON p.id = t.post_id WHERE p.user_id = $1 FOR UPDATE OF t`, userID)
		statuses, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if slices.Contains(statuses, "publishing") {
			return ErrLocked
		}
		// Post lebih dulu: media yang masih dipakai post tidak bisa dihapus.
		if _, err := tx.Exec(ctx, `DELETE FROM posts WHERE user_id = $1`, userID); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, `DELETE FROM media WHERE user_id = $1 RETURNING path`, userID)
		if files, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
		return affected(tag, err, ErrNotFound)
	})
	return files, translate(err)
}

func (s *Store) CreateOAuthState(ctx context.Context, state, userID, provider string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO oauth_states (state_hash, user_id, provider, expires_at) VALUES ($1, $2, $3, now() + interval '15 minutes')`, secret.Hash(state), userID, provider)
	return err
}

// ConsumeOAuthState memastikan state hanya terpakai sekali, oleh pengguna yang sama.
func (s *Store) ConsumeOAuthState(ctx context.Context, state, userID, provider string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM oauth_states WHERE state_hash = $1 AND user_id = $2 AND provider = $3 AND expires_at > now()`, secret.Hash(state), userID, provider)
	return affected(tag, err, ErrNotFound)
}

func (s *Store) Cleanup(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
	_, err2 := s.db.Exec(ctx, `DELETE FROM oauth_states WHERE expires_at < now()`)
	return errors.Join(err, err2)
}

// ---- media ----

type Media struct {
	ID         string    `json:"id"`
	Filename   string    `json:"filename"`
	Path       string    `json:"-"`
	MIME       string    `json:"mime"`
	Size       int64     `json:"size"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	DurationMS int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
	Archived   bool      `json:"archived"` // videonya sudah dihapus; berkasnya tinggal gambar pratinjau
}

const mediaCols = `m.id, m.filename, m.path, m.mime, m.size, m.width, m.height, m.duration_ms, m.created_at, m.archived_at IS NOT NULL`

func (m *Media) fields() []any {
	return []any{&m.ID, &m.Filename, &m.Path, &m.MIME, &m.Size, &m.Width, &m.Height, &m.DurationMS, &m.CreatedAt, &m.Archived}
}

func scanMedia(r pgx.CollectableRow) (m Media, err error) {
	err = r.Scan(m.fields()...)
	return
}

func (s *Store) CreateMedia(ctx context.Context, userID string, m Media) (Media, error) {
	err := s.db.QueryRow(ctx, `INSERT INTO media (user_id, filename, path, mime, size, width, height, duration_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, created_at`,
		userID, m.Filename, m.Path, m.MIME, m.Size, m.Width, m.Height, m.DurationMS).Scan(&m.ID, &m.CreatedAt)
	return m, translate(err)
}

func (s *Store) ListMedia(ctx context.Context, userID string) ([]Media, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+mediaCols+` FROM media m WHERE user_id = $1 AND archived_at IS NULL ORDER BY created_at DESC LIMIT 200`, userID)
	return pgx.CollectRows(rows, scanMedia)
}

func (s *Store) GetMedia(ctx context.Context, userID, id string) (Media, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+mediaCols+` FROM media m WHERE id = $1 AND user_id = $2`, id, userID)
	m, err := pgx.CollectExactlyOneRow(rows, scanMedia)
	return m, translate(err)
}

// GetPublicMedia hanya boleh dipanggil setelah tanda tangan URL diverifikasi.
func (s *Store) GetPublicMedia(ctx context.Context, id string) (Media, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+mediaCols+` FROM media m WHERE id = $1`, id)
	m, err := pgx.CollectExactlyOneRow(rows, scanMedia)
	return m, translate(err)
}

func (s *Store) DeleteMedia(ctx context.Context, userID, id string) (path string, err error) {
	err = s.db.QueryRow(ctx, `DELETE FROM media WHERE id = $1 AND user_id = $2 RETURNING path`, id, userID).Scan(&path)
	return path, translate(err)
}
