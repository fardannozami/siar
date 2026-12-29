package worker

import (
	"context"
	"log/slog"
	"time"
)

// videoAge adalah jeda sebelum video yang sudah terbit dihapus dari server; cukup untuk
// memeriksa hasilnya di platform dan mengirim ulang bila ditolak.
const videoAge = 7 * 24 * time.Hour

func (w *Worker) archiveVideos(ctx context.Context) {
	list, err := w.Store.SettledVideos(ctx, videoAge)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("gagal membaca video lama", "err", err)
		}
		return
	}
	for _, m := range list {
		if ctx.Err() != nil {
			return
		}
		// Tanpa pratinjau, videonya dibiarkan.
		p, err := w.Library.Preview(ctx, m)
		if err != nil {
			slog.Warn("video lama belum dihapus", "media", m.ID, "err", err)
			continue
		}
		done, err := w.Store.ArchiveVideo(ctx, m.ID, videoAge, p)
		if err != nil {
			// Hasil commit bisa tidak diketahui, jadi kedua berkas dibiarkan.
			slog.Error("gagal mengarsipkan video", "media", m.ID, "err", err)
			continue
		}
		drop := m.Path
		if !done {
			drop = p.Path
		}
		if err := w.Library.Remove(drop); err != nil {
			slog.Error("berkas lama masih tertinggal", "file", drop, "err", err)
		} else if done {
			slog.Info("video lama diganti pratinjau", "media", m.ID, "bytes", m.Size-p.Size)
		}
	}
}
