package httpapi

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/fardannozami/siar/internal/media"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

// ---- media ----

func (s *Server) listMedia(w http.ResponseWriter, r *http.Request, u store.User) error {
	ms, err := s.Store.ListMedia(r.Context(), u.ID)
	return list(w, ms, err)
}

func (s *Server) uploadMedia(w http.ResponseWriter, r *http.Request, u store.User) error {
	r.Body = http.MaxBytesReader(w, r.Body, s.Config.MaxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return fail(http.StatusBadRequest, "unggahan harus multipart")
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "file" {
		return fail(http.StatusBadRequest, "file tidak ada")
	}
	m, err := s.Library.Save(r.Context(), part.FileName(), part)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return fail(http.StatusRequestEntityTooLarge, "file terlalu besar")
		}
		if errors.Is(err, media.ErrUnsupported) || errors.Is(err, media.ErrTooManyPix) {
			return fail(http.StatusUnsupportedMediaType, err.Error())
		}
		return err
	}
	saved, err := s.Store.CreateMedia(r.Context(), u.ID, m)
	if err != nil {
		_ = s.Library.Remove(m.Path)
		return err
	}
	return reply(w, http.StatusCreated, saved)
}

func (s *Server) mediaFile(w http.ResponseWriter, r *http.Request, u store.User) error {
	m, err := s.Store.GetMedia(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	s.serve(w, r, m)
	return nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, m store.Media) {
	w.Header().Set("Content-Type", m.MIME)
	http.ServeFile(w, r, s.Library.Path(m.Path))
}

// publicMedia dipakai server Instagram, Threads, dan TikTok untuk mengambil media.
func (s *Server) publicMedia(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id := strings.TrimSuffix(file, path.Ext(file))
	if !s.Library.Verify(id, r.PathValue("exp"), r.PathValue("sig")) {
		http.NotFound(w, r)
		return
	}
	m, err := s.Store.GetPublicMedia(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.serve(w, r, m)
}

func (s *Server) deleteMedia(w http.ResponseWriter, r *http.Request, u store.User) error {
	p, err := s.Store.DeleteMedia(r.Context(), u.ID, r.PathValue("id"))
	if errors.Is(err, store.ErrConflict) {
		return fail(http.StatusConflict, "media masih dipakai oleh sebuah post")
	}
	if err != nil {
		return err
	}
	if err := s.Library.Remove(p); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- post ----

type Issue struct {
	ChannelID string `json:"channel_id,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Message   string `json:"message"`
}

func (s *Server) listPosts(w http.ResponseWriter, r *http.Request, u store.User) error {
	from, err1 := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil {
		return fail(http.StatusBadRequest, "parameter from dan to wajib berformat RFC 3339")
	}
	ps, err := s.Store.ListPosts(r.Context(), u.ID, from, to)
	return list(w, ps, err)
}

func (s *Server) getPost(w http.ResponseWriter, r *http.Request, u store.User) error {
	p, err := s.Store.GetPost(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, p)
}

func (s *Server) savePost(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in store.PostInput
	if err := read(w, r, &in); err != nil {
		return err
	}
	p, err := s.save(r.Context(), u, r.PathValue("id"), in)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, p)
}

// save memvalidasi lalu menyimpan post; id kosong berarti post baru.
func (s *Server) save(ctx context.Context, u store.User, id string, in store.PostInput) (store.Post, error) {
	if in.ScheduledAt.IsZero() {
		return store.Post{}, fail(http.StatusUnprocessableEntity, "waktu terbit wajib diisi")
	}
	if !in.Draft {
		issues, err := s.check(ctx, u, in)
		if err != nil {
			return store.Post{}, err
		}
		if len(issues) > 0 {
			return store.Post{}, &apiError{status: http.StatusUnprocessableEntity, Msg: "Post belum siap dijadwalkan", Issues: issues}
		}
		if now := time.Now(); in.ScheduledAt.Before(now) {
			in.ScheduledAt = now // waktu lampau berarti "terbitkan sekarang"
		}
	}
	id, err := s.Store.SavePost(ctx, u.ID, id, in)
	if err != nil {
		return store.Post{}, err
	}
	return s.Store.GetPost(ctx, u.ID, id)
}

// check menjalankan aturan tiap platform sebelum post masuk antrean.
func (s *Server) check(ctx context.Context, u store.User, in store.PostInput) ([]Issue, error) {
	if len(in.Targets) == 0 {
		return []Issue{{Message: "pilih minimal satu kanal"}}, nil
	}
	items := make([]store.Media, len(in.MediaIDs))
	for i, id := range in.MediaIDs {
		m, err := s.Store.GetMedia(ctx, u.ID, id)
		if err != nil {
			return nil, err
		}
		if m.Archived {
			return []Issue{{Message: m.Filename + " sudah dihapus dari server setelah terbit; unggah lagi"}}, nil
		}
		items[i] = m
	}
	files := s.Library.ForProvider(items)
	var issues []Issue
	for _, t := range in.Targets {
		c, err := s.Store.GetChannel(ctx, u.ID, t.ChannelID)
		if err != nil {
			return nil, err
		}
		add := func(msg string) { issues = append(issues, Issue{c.ID, c.Name, msg}) }
		p, ok := s.Providers.Get(c.Provider)
		if !ok {
			add("platform belum dikonfigurasi di server")
			continue
		}
		if c.Status != "active" {
			add("kanal perlu dihubungkan ulang")
		}
		content := in.Content
		if t.Content != nil {
			content = *t.Content
		}
		for _, msg := range p.Validate(provider.Post{Content: content, Media: files, Settings: t.Settings}) {
			add(msg)
		}
		if pullsMedia(c.Provider, files) && !s.Config.Secure() {
			add("platform ini mengambil media lewat internet; PUBLIC_URL server harus berupa HTTPS publik")
		}
	}
	return issues, nil
}

func pullsMedia(id string, files []provider.Media) bool {
	switch id {
	case "instagram", "threads":
		return len(files) > 0
	case "tiktok":
		return len(files) > 0 && !files[0].IsVideo()
	}
	return false
}

func (s *Server) reschedule(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct {
		ScheduledAt time.Time `json:"scheduled_at"`
	}
	if err := read(w, r, &in); err != nil {
		return err
	}
	if in.ScheduledAt.Before(time.Now()) {
		return fail(http.StatusUnprocessableEntity, "waktu terbit sudah lewat")
	}
	if err := s.Store.Reschedule(r.Context(), u.ID, r.PathValue("id"), in.ScheduledAt); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deletePost(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.Store.DeletePost(r.Context(), u.ID, r.PathValue("id")); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) retry(w http.ResponseWriter, r *http.Request, u store.User) error {
	var in struct{ Force bool }
	if err := read(w, r, &in); err != nil {
		return err
	}
	if err := s.Store.Retry(r.Context(), u.ID, r.PathValue("id"), in.Force); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) confirm(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.Store.Confirm(r.Context(), u.ID, r.PathValue("id")); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}
