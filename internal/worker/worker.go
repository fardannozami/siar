// Package worker menerbitkan post yang jatuh tempo dan menjaga token tetap segar.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/fardannozami/siar/internal/media"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

const (
	lease       = 3 * time.Minute
	maxAttempts = 8
	maxDuration = 3 * time.Hour
	drainTime   = 30 * time.Second
)

type Worker struct {
	Store     *store.Store
	Library   *media.Library
	Providers *provider.Registry
	Slots     int
	Interval  time.Duration
	// ReplyInterval adalah jeda pemeriksaan komentar; nol mematikannya.
	ReplyInterval time.Duration
	AILocal       bool // alamat API AI boleh menunjuk ke jaringan server
}

// Run berjalan sampai ctx dibatalkan, lalu memberi waktu pekerjaan aktif untuk selesai.
func (w *Worker) Run(ctx context.Context) {
	jobs, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, w.Slots)
	tick := time.NewTicker(w.Interval)
	defer tick.Stop()
	wg.Go(func() { w.maintain(ctx) })
	wg.Go(func() { w.replies(ctx) })

	for {
		if free := w.Slots - len(slots); free > 0 {
			claims, err := w.Store.Claim(ctx, free, lease)
			if err != nil && ctx.Err() == nil {
				slog.Error("gagal mengambil antrean", "err", err)
			}
			for _, c := range claims {
				slots <- struct{}{}
				wg.Go(func() {
					defer func() { <-slots }()
					w.process(jobs, c)
				})
			}
		}
		select {
		case <-ctx.Done():
			t := time.AfterFunc(drainTime, cancel)
			wg.Wait()
			t.Stop()
			return
		case <-tick.C:
		}
	}
}

func (w *Worker) process(ctx context.Context, c store.Claim) {
	log := slog.With("target", c.TargetID, "provider", c.Provider)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go w.keepLock(ctx, cancel, c)

	job := &provider.Job{AccountID: c.AccountID, State: map[string]string{}}
	job.SaveFunc = func(ctx context.Context, st map[string]string) error { return w.Store.SaveState(ctx, c, st) }
	res, err := w.step(ctx, c, job)

	// Hasil tetap harus tersimpan walau pekerjaan dibatalkan.
	sctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if err == nil && !res.Done && time.Since(c.StartedAt) > maxDuration {
		err = &provider.Error{Kind: provider.Transient, Msg: "Platform tidak selesai memproses dalam 3 jam"}
	}
	retry := provider.KindOf(err) == provider.Transient && c.Attempts+1 < maxAttempts && time.Since(c.StartedAt) < maxDuration

	var saveErr error
	switch {
	case err == nil && res.Done:
		log.Info("post terbit", "url", res.URL)
		saveErr = w.Store.Finish(sctx, c, job.State, store.Outcome{Status: "published", ExternalID: res.ExternalID, URL: res.URL})
	case err == nil:
		saveErr = w.Store.Requeue(sctx, c, job.State, res.Wait, c.Attempts, "")
	case retry:
		wait := min(30*time.Second<<c.Attempts, 15*time.Minute)
		log.Warn("percobaan gagal, akan diulang", "attempt", c.Attempts+1, "wait", wait, "err", err)
		saveErr = w.Store.Requeue(sctx, c, job.State, wait, c.Attempts+1, err.Error())
	default:
		log.Error("post gagal", "err", err)
		saveErr = w.fail(sctx, c, job, err)
	}
	if saveErr != nil {
		log.Error("gagal menyimpan hasil", "err", saveErr)
	}
}

// keepLock memperpanjang kunci selama upload panjang.
func (w *Worker) keepLock(ctx context.Context, cancel context.CancelFunc, c store.Claim) {
	t := time.NewTicker(lease / 4)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := w.Store.Heartbeat(ctx, c, lease); errors.Is(err, store.ErrLostLock) {
				cancel()
				return
			}
		}
	}
}

func (w *Worker) fail(ctx context.Context, c store.Claim, job *provider.Job, cause error) error {
	kind, status := provider.KindOf(cause), "failed"
	// Hanya penolakan tegas yang membuktikan konten belum terbit.
	if kind == provider.Uncertain || (job.Committing() && kind != provider.Permanent) {
		status = "uncertain"
	}
	if kind == provider.Auth {
		if err := w.Store.MarkNeedsReconnect(ctx, c.ChannelID); err != nil {
			return err
		}
	}
	return w.Store.Finish(ctx, c, job.State, store.Outcome{Status: status, Error: cause.Error()})
}

func (w *Worker) step(ctx context.Context, c store.Claim, job *provider.Job) (res provider.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			e := &provider.Error{Kind: provider.Permanent, Msg: fmt.Sprintf("kesalahan internal: %v", r)}
			if job.Committing() {
				e.Kind = provider.Uncertain
			}
			err = e
		}
	}()
	if err := json.Unmarshal(c.State, &job.State); err != nil {
		return res, err
	}
	p, ok := w.Providers.Get(c.Provider)
	if !ok {
		return res, &provider.Error{Kind: provider.Permanent, Msg: "Integrasi " + c.Provider + " tidak dikonfigurasi di server"}
	}
	if job.Token, err = w.Store.FreshToken(ctx, c.ChannelID, p, false); err != nil {
		return res, err
	}
	items, err := w.Store.PostMedia(ctx, c.PostID)
	if err != nil {
		return res, err
	}
	job.Post = provider.Post{Content: c.Content, Settings: c.Settings, Media: w.Library.ForProvider(items)}
	return p.Step(ctx, job)
}

// maintain membersihkan data lama dan memperbarui token kanal yang jarang dipakai agar tidak kedaluwarsa.
func (w *Worker) maintain(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := w.Store.Cleanup(ctx); err != nil && ctx.Err() == nil {
			slog.Error("pembersihan gagal", "err", err)
		}
		list, err := w.Store.RefreshCandidates(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("gagal membaca token", "err", err)
		}
		for _, c := range list {
			w.refreshIdle(ctx, c)
		}
		w.archiveVideos(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (w *Worker) refreshIdle(ctx context.Context, c store.RefreshCandidate) {
	p, ok := w.Providers.Get(c.Provider)
	if !ok {
		return
	}
	longLived := p.RefreshBefore() > time.Hour
	due := longLived && c.ExpiresAt != nil && time.Until(*c.ExpiresAt) < p.RefreshBefore()
	idle := !longLived && time.Since(c.UpdatedAt) > 7*24*time.Hour
	if !due && !idle {
		return
	}
	if _, err := w.Store.FreshToken(ctx, c.ID, p, true); err != nil {
		slog.Warn("gagal memperbarui token", "channel", c.ID, "err", err)
		if provider.KindOf(err) == provider.Auth {
			if err := w.Store.MarkNeedsReconnect(ctx, c.ID); err != nil {
				slog.Error("gagal menandai kanal", "channel", c.ID, "err", err)
			}
		}
	}
}
