package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// settled memilih video yang semua post pemakainya sudah terbit di semua kanalnya
// lebih lama dari $1 detik. Post tanpa kanal, draf, dan yang gagal menahan videonya.
const settled = `m.archived_at IS NULL AND m.mime LIKE 'video/%'
	AND EXISTS (SELECT 1 FROM post_media pm WHERE pm.media_id = m.id)
	AND NOT EXISTS (SELECT 1 FROM post_media pm LEFT JOIN post_targets t ON t.post_id = pm.post_id
		WHERE pm.media_id = m.id AND (t.id IS NULL OR t.status <> 'published' OR t.published_at IS NULL
			OR t.published_at > now() - make_interval(secs => $1)))`

func (s *Store) SettledVideos(ctx context.Context, age time.Duration) ([]Media, error) {
	rows, _ := s.db.Query(ctx, `SELECT `+mediaCols+` FROM media m WHERE `+settled+` ORDER BY m.created_at`, age.Seconds())
	return pgx.CollectRows(rows, scanMedia)
}

// ArchiveVideo mengganti berkas video dengan pratinjaunya. Hasil false berarti videonya
// keburu dipakai lagi atau dihapus, jadi berkas aslinya harus dibiarkan.
func (s *Store) ArchiveVideo(ctx context.Context, id string, age time.Duration, preview Media) (done bool, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Kunci dulu, baru periksa: SavePost bisa sedang memasang video ini ke post baru.
		var locked string
		if err := tx.QueryRow(ctx, `SELECT id FROM media WHERE id = $1 FOR UPDATE`, id).Scan(&locked); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE media m SET path = $3, mime = $4, size = $5, archived_at = now()
			WHERE m.id = $2 AND `+settled, age.Seconds(), id, preview.Path, preview.MIME, preview.Size)
		done = tag.RowsAffected() == 1
		return err
	})
	return done && err == nil, err
}
