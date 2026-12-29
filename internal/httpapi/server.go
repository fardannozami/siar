// Package httpapi menyajikan API JSON dan frontend Vue yang ter-embed.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/fardannozami/siar/internal/config"
	"github.com/fardannozami/siar/internal/media"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

type Server struct {
	Config    config.Config
	Store     *store.Store
	Library   *media.Library
	Providers *provider.Registry
	Web       fs.FS
	Google    *provider.Google // nil = login Google mati

	logins limiter
}

type apiError struct {
	status int
	Msg    string  `json:"error"`
	Issues []Issue `json:"issues,omitempty"`
}

func (e *apiError) Error() string { return e.Msg }

func fail(status int, msg string) error { return &apiError{status: status, Msg: msg} }

type handler func(w http.ResponseWriter, r *http.Request) error
type authed func(w http.ResponseWriter, r *http.Request, u store.User) error

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	pub := func(pattern string, h handler) { mux.Handle(pattern, wrap(h)) }
	auth := func(pattern string, h authed) {
		mux.Handle(pattern, wrap(func(w http.ResponseWriter, r *http.Request) error {
			u, err := s.user(r)
			if err != nil {
				return err
			}
			return h(w, r, u)
		}))
	}

	pub("GET /healthz", func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Store.Ping(r.Context()); err != nil {
			return fail(http.StatusServiceUnavailable, "database tidak tersedia")
		}
		return reply(w, http.StatusOK, map[string]bool{"ok": true})
	})
	pub("GET /api/setup", s.setup)
	pub("POST /api/auth/register", s.register)
	pub("POST /api/auth/login", s.login)
	pub("POST /api/auth/logout", s.logout)
	pub("GET /api/auth/google/start", s.googleLogin)
	mux.HandleFunc("GET /api/auth/google/callback", s.googleCallback)
	auth("POST /api/account/google/link", s.googleLink)
	auth("POST /api/account/google/unlink", s.googleUnlink)
	auth("GET /api/me", func(w http.ResponseWriter, _ *http.Request, u store.User) error { return reply(w, http.StatusOK, u) })

	auth("GET /api/account", s.account)
	auth("POST /api/account/password", s.changePassword)
	auth("POST /api/account/logout-others", s.logoutOthers)
	auth("POST /api/account/delete", s.deleteAccount)

	auth("GET /api/providers", s.listProviders)
	auth("GET /api/oauth/{provider}/start", s.oauthStart)
	mux.HandleFunc("GET /api/oauth/{provider}/callback", s.oauthCallback)
	pub("POST /api/oauth/{provider}/deauthorize", s.deauthorized)
	pub("POST /api/oauth/{provider}/delete", s.deletionRequested)
	auth("GET /api/channels", s.listChannels)
	auth("DELETE /api/channels/{id}", s.deleteChannel)
	auth("GET /api/channels/{id}/creator-info", s.creatorInfo)

	auth("GET /api/channels/{id}/media", s.channelMedia)

	auth("GET /api/ai", s.getAI)
	auth("PUT /api/ai", s.saveAI)
	auth("DELETE /api/ai", s.deleteAI)
	auth("GET /api/ai/models", s.aiModels)
	auth("GET /api/channels/{id}/persona", s.getPersona)
	auth("PUT /api/channels/{id}/persona", s.savePersona)
	auth("POST /api/channels/{id}/persona/learn", s.learnPersona)
	auth("POST /api/channels/{id}/persona/try", s.tryPersona)

	auth("GET /api/auto-replies", s.listReplies)
	auth("GET /api/auto-replies/log", s.replyLog)
	auth("GET /api/auto-replies/drafts", s.listDrafts)
	auth("GET /api/auto-replies/drafts/count", s.countDrafts)
	auth("POST /api/auto-replies/drafts/{id}/send", s.sendDraft)
	auth("POST /api/auto-replies/drafts/{id}/rewrite", s.rewriteDraft)
	auth("DELETE /api/auto-replies/drafts/{id}", s.dismissDraft)
	auth("POST /api/auto-replies", s.saveReply)
	auth("PUT /api/auto-replies/{id}", s.saveReply)
	auth("DELETE /api/auto-replies/{id}", s.deleteReply)

	auth("GET /api/media", s.listMedia)
	auth("POST /api/media", s.uploadMedia)
	auth("GET /api/media/{id}/file", s.mediaFile)
	auth("DELETE /api/media/{id}", s.deleteMedia)
	mux.HandleFunc("GET /m/{exp}/{sig}/{file}", s.publicMedia)

	auth("GET /api/posts", s.listPosts)
	auth("POST /api/posts", s.savePost)
	auth("GET /api/posts/{id}", s.getPost)
	auth("PUT /api/posts/{id}", s.savePost)
	auth("DELETE /api/posts/{id}", s.deletePost)
	auth("POST /api/posts/{id}/reschedule", s.reschedule)
	auth("POST /api/targets/{id}/retry", s.retry)
	auth("POST /api/targets/{id}/confirm", s.confirm)

	auth("GET /api/tokens", s.listTokens)
	auth("POST /api/tokens", s.createToken)
	auth("DELETE /api/tokens/{id}", s.deleteToken)
	mux.Handle("/mcp", s.mcpHandler())
	pub("POST /u/{user}/{exp}/{sig}", s.signedUpload)

	pub("/api/", func(http.ResponseWriter, *http.Request) error {
		return fail(http.StatusNotFound, "endpoint tidak ditemukan")
	})
	mux.HandleFunc("GET /privacy", s.privacy("privacy"))
	mux.HandleFunc("GET /terms", s.privacy("terms"))
	mux.HandleFunc("GET /data-deletion", s.privacy("deletion"))
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("/", s.spa)

	return s.securityHeaders(bodyDeadline(http.NewCrossOriginProtection().Handler(mux), bodyTimeout, uploadStall))
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if s.Config.Secure() {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func wrap(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		ae, ok := errors.AsType[*apiError](err)
		switch {
		case ok:
		case errors.Is(err, store.ErrNotFound):
			ae = &apiError{status: http.StatusNotFound, Msg: err.Error()}
		case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrLocked):
			ae = &apiError{status: http.StatusConflict, Msg: err.Error()}
		default:
			if r.Context().Err() == nil {
				slog.Error("permintaan gagal", "method", r.Method, "path", r.URL.Path, "err", err)
			}
			ae = &apiError{status: http.StatusInternalServerError, Msg: "terjadi kesalahan di server"}
		}
		_ = reply(w, ae.status, ae)
	})
}

func reply(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func list[T any](w http.ResponseWriter, v []T, err error) error {
	if err != nil {
		return err
	}
	if v == nil {
		v = []T{}
	}
	return reply(w, http.StatusOK, v)
}

func read(w http.ResponseWriter, r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		return fail(http.StatusBadRequest, "isi permintaan tidak valid")
	}
	return nil
}

// spa menyajikan aset; rute yang tidak dikenal jatuh ke index.html untuk vue-router.
func (s *Server) spa(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if st, err := fs.Stat(s.Web, name); name != "" && err == nil && !st.IsDir() {
		if strings.HasPrefix(name, "assets/") { // nama file mengandung hash
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, s.Web, name)
		return
	}
	// Aset versi lama dan pencarian OAuth oleh klien MCP; jangan dibalas HTML.
	if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, ".well-known/") {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(s.Web, "index.html")
	if err != nil {
		http.Error(w, "Frontend belum dibangun. Jalankan: make web", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

func timeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
