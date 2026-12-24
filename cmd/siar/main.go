package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fardannozami/siar/internal/config"
	"github.com/fardannozami/siar/internal/httpapi"
	"github.com/fardannozami/siar/internal/media"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
	"github.com/fardannozami/siar/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("siar berhenti", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	box, err := secret.New(cfg.AppKey)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DatabaseURL, box)
	if err != nil {
		return err
	}
	defer st.Close()
	lib, err := media.New(cfg.DataDir, cfg.PublicURL, box)
	if err != nil {
		return err
	}
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	reg := providers(cfg)
	slog.Info("siar berjalan", "addr", cfg.Addr, "public_url", cfg.PublicURL, "platform", reg.IDs())

	api := &httpapi.Server{Config: cfg, Store: st, Library: lib, Providers: reg, Web: dist}
	if a := cfg.Google; a.Configured() {
		api.Google = provider.NewGoogle(a.ID, a.Secret, cfg.PublicURL+"/api/auth/google/callback")
	}
	srv := &http.Server{Addr: cfg.Addr, Handler: api.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
			stop()
		}
	}()

	w := &worker.Worker{Store: st, Library: lib, Providers: reg, Slots: cfg.Workers, Interval: 2 * time.Second, ReplyInterval: time.Minute, AILocal: cfg.AILocal}
	w.Run(ctx) // kembali setelah sinyal berhenti dan pekerjaan aktif selesai

	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(sctx)
	select {
	case e := <-failed:
		return e
	default:
		return err
	}
}

func providers(c config.Config) *provider.Registry {
	redirect := func(id string) string { return c.PublicURL + "/api/oauth/" + id + "/callback" }
	var ps []provider.Provider
	if a := c.Instagram; a.Configured() {
		ps = append(ps, provider.NewInstagram(a.ID, a.Secret, redirect("instagram"), c.MetaVersion))
	}
	if a := c.Threads; a.Configured() {
		ps = append(ps, provider.NewThreads(a.ID, a.Secret, redirect("threads")))
	}
	if a := c.YouTube; a.Configured() {
		ps = append(ps, provider.NewYouTube(a.ID, a.Secret, redirect("youtube")))
	}
	if a := c.TikTok; a.Configured() {
		ps = append(ps, provider.NewTikTok(a.ID, a.Secret, redirect("tiktok")))
	}
	if a := c.LinkedIn; a.Configured() {
		ps = append(ps, provider.NewLinkedIn(a.ID, a.Secret, redirect("linkedin"), c.LinkedInVersion, c.LinkedInPages))
	}
	if c.Demo {
		ps = append(ps, &provider.Demo{Redirect: redirect("demo")})
	}
	return provider.NewRegistry(ps...)
}
