package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type Target struct {
	ID          string          `json:"id"`
	PostID      string          `json:"-"`
	ChannelID   string          `json:"channel_id"`
	Provider    string          `json:"provider"`
	ChannelName string          `json:"channel_name"`
	Content     *string         `json:"content"`
	Settings    json.RawMessage `json:"settings"`
	Status      string          `json:"status"`
	URL         string          `json:"url"`
	Error       string          `json:"error"`
	Attempts    int             `json:"attempts"`
	PublishedAt *time.Time      `json:"published_at"`
}

type Post struct {
	ID          string    `json:"id"`
	Content     string    `json:"content"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Targets     []Target  `json:"targets"`
	Media       []Media   `json:"media"`
}

type TargetInput struct {
	ChannelID string          `json:"channel_id"`
	Content   *string         `json:"content"`
	Settings  json.RawMessage `json:"settings"`
}

type PostInput struct {
	Content     string        `json:"content"`
	ScheduledAt time.Time     `json:"scheduled_at"`
	Draft       bool          `json:"draft"`
	MediaIDs    []string      `json:"media_ids"`
	Targets     []TargetInput `json:"targets"`
}

func (s *Store) ListPosts(ctx context.Context, userID string, from, to time.Time) ([]Post, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, content, scheduled_at FROM posts
		WHERE user_id = $1 AND scheduled_at >= $2 AND scheduled_at < $3 ORDER BY scheduled_at LIMIT 1000`, userID, from, to)
	return s.loadPosts(ctx, rows)
}

func (s *Store) GetPost(ctx context.Context, userID, id string) (Post, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, content, scheduled_at FROM posts WHERE user_id = $1 AND id = $2`, userID, id)
	ps, err := s.loadPosts(ctx, rows)
	if err != nil {
		return Post{}, translate(err)
	}
	if len(ps) == 0 {
		return Post{}, ErrNotFound
	}
	return ps[0], nil
}

func (s *Store) loadPosts(ctx context.Context, rows pgx.Rows) ([]Post, error) {
	posts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Post, error) {
		p := Post{Targets: []Target{}, Media: []Media{}}
		err := r.Scan(&p.ID, &p.Content, &p.ScheduledAt)
		return p, err
	})
	if err != nil || len(posts) == 0 {
		return posts, err
	}
	index, ids := map[string]*Post{}, make([]string, len(posts))
	for i := range posts {
		ids[i], index[posts[i].ID] = posts[i].ID, &posts[i]
	}
	trows, _ := s.db.Query(ctx, `SELECT t.id, t.post_id, t.channel_id, c.provider, c.name, t.content, t.settings,
			t.status, t.url, t.error, t.attempts, t.published_at
		FROM post_targets t JOIN channels c ON c.id = t.channel_id
		WHERE t.post_id = ANY($1::uuid[]) ORDER BY c.created_at`, ids)
	targets, err := pgx.CollectRows(trows, pgx.RowToStructByPos[Target])
	if err != nil {
		return nil, err
	}
	for _, t := range targets {
		index[t.PostID].Targets = append(index[t.PostID].Targets, t)
	}
	mrows, _ := s.db.Query(ctx, `SELECT pm.post_id, `+mediaCols+` FROM post_media pm JOIN media m ON m.id = pm.media_id
		WHERE pm.post_id = ANY($1::uuid[]) ORDER BY pm.position`, ids)
	var pid string
	var m Media
	_, err = pgx.ForEachRow(mrows, append([]any{&pid}, m.fields()...), func() error {
		index[pid].Media = append(index[pid].Media, m)
		return nil
	})
	return posts, err
}

// SavePost membuat post baru (id kosong) atau mengganti isi post yang belum diproses.
func (s *Store) SavePost(ctx context.Context, userID, id string, in PostInput) (string, error) {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO posts (user_id, content, scheduled_at) VALUES ($1, $2, $3) RETURNING id`,
				userID, in.Content, in.ScheduledAt).Scan(&id); err != nil {
				return err
			}
		} else {
			if err := lockEditable(ctx, tx, userID, id); err != nil {
				return err
			}
			b := &pgx.Batch{}
			b.Queue(`UPDATE posts SET content = $2, scheduled_at = $3, updated_at = now() WHERE id = $1`, id, in.Content, in.ScheduledAt)
			b.Queue(`DELETE FROM post_targets WHERE post_id = $1`, id)
			b.Queue(`DELETE FROM post_media WHERE post_id = $1`, id)
			if err := tx.SendBatch(ctx, b).Close(); err != nil {
				return err
			}
		}
		for i, m := range in.MediaIDs {
			tag, err := tx.Exec(ctx, `INSERT INTO post_media (post_id, media_id, position)
				SELECT $1, id, $3 FROM media WHERE id = $2 AND user_id = $4 AND archived_at IS NULL FOR SHARE`, id, m, i, userID)
			if err := affected(tag, err, ErrNotFound); err != nil {
				return err
			}
		}
		status, next := "scheduled", &in.ScheduledAt
		if in.Draft {
			status, next = "draft", nil
		}
		for _, t := range in.Targets {
			if len(t.Settings) == 0 {
				t.Settings = json.RawMessage(`{}`)
			}
			tag, err := tx.Exec(ctx, `INSERT INTO post_targets (post_id, channel_id, content, settings, status, next_run_at)
				SELECT $1, id, $3, $4, $5, $6 FROM channels WHERE id = $2 AND user_id = $7 AND status <> 'disconnected'`,
				id, t.ChannelID, t.Content, t.Settings, status, next, userID)
			if err := affected(tag, err, ErrNotFound); err != nil {
				return err
			}
		}
		return nil
	})
	return id, translate(err)
}

// lockTargets mengunci post beserta targetnya agar tidak balapan dengan worker.
func lockTargets(ctx context.Context, tx pgx.Tx, userID, id string) ([]string, error) {
	var x int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM posts WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID).Scan(&x); err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT status FROM post_targets WHERE post_id = $1 FOR UPDATE`, id)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func lockEditable(ctx context.Context, tx pgx.Tx, userID, id string) error {
	statuses, err := lockTargets(ctx, tx, userID, id)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(statuses, func(s string) bool { return s != "draft" && s != "scheduled" }) {
		return ErrLocked
	}
	return nil
}

func (s *Store) Reschedule(ctx context.Context, userID, id string, at time.Time) error {
	return translate(pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockEditable(ctx, tx, userID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET scheduled_at = $2, updated_at = now() WHERE id = $1`, id, at); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE post_targets SET next_run_at = $2 WHERE post_id = $1 AND status = 'scheduled'`, id, at)
		return err
	}))
}

// DeletePost menolak bila ada target yang sedang diterbitkan.
func (s *Store) DeletePost(ctx context.Context, userID, id string) error {
	return translate(pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		statuses, err := lockTargets(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		if slices.Contains(statuses, "publishing") {
			return ErrLocked
		}
		_, err = tx.Exec(ctx, `DELETE FROM posts WHERE id = $1`, id)
		return err
	}))
}

// Retry mengulang dari awal. Target 'uncertain' butuh force karena berisiko ganda.
func (s *Store) Retry(ctx context.Context, userID, targetID string, force bool) error {
	tag, err := s.db.Exec(ctx, `UPDATE post_targets t
		SET status = 'scheduled', state = '{}', attempts = 0, error = '', started_at = NULL, next_run_at = now()
		FROM posts p, channels c
		WHERE p.id = t.post_id AND c.id = t.channel_id AND c.status <> 'disconnected' AND t.id = $1 AND p.user_id = $2
		AND (t.status = 'failed' OR (t.status = 'uncertain' AND $3))`, targetID, userID, force)
	return affected(tag, err, ErrLocked)
}

// Confirm menandai target 'uncertain' sebagai sudah terbit setelah dicek pengguna.
func (s *Store) Confirm(ctx context.Context, userID, targetID string) error {
	tag, err := s.db.Exec(ctx, `UPDATE post_targets t SET status = 'published', error = '', published_at = now()
		FROM posts p WHERE p.id = t.post_id AND t.id = $1 AND p.user_id = $2 AND t.status = 'uncertain'`, targetID, userID)
	return affected(tag, err, ErrLocked)
}
