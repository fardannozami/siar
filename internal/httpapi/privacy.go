package httpapi

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/fardannozami/siar/internal/store"
)

//go:embed privacy.html
var privacyHTML string

//go:embed terms.html
var termsHTML string

var privacyPage = template.Must(template.Must(template.New("privacy").Parse(privacyHTML)).Parse(termsHTML))

// privacy menyajikan kebijakan privasi, ketentuan layanan, atau petunjuk penghapusan data tanpa
// login dan tanpa JavaScript, supaya bisa dibaca pemeriksa dari platform.
func (s *Server) privacy(page string) http.HandlerFunc {
	deletion := page == "deletion"
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Config.ContactEmail == "" {
			http.Error(w, "Halaman ini belum tersedia: CONTACT_EMAIL belum diisi.", http.StatusNotFound)
			return
		}
		host := s.Config.PublicURL
		if u, err := url.Parse(host); err == nil {
			host = u.Host
		}
		data := map[string]any{"Email": s.Config.ContactEmail, "Host": host, "Deletion": deletion, "Terms": page == "terms"}
		if code := r.URL.Query().Get("id"); deletion && code != "" {
			d, err := s.Store.GetDeletionRequest(r.Context(), code)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				slog.Error("gagal membaca permintaan penghapusan", "err", err)
				http.Error(w, "terjadi kesalahan di server", http.StatusInternalServerError)
				return
			}
			data["Status"] = map[string]any{"Known": err == nil, "Found": d.Found, "At": d.At.UTC().Format("2006-01-02 15:04 UTC")}
		}
		var b bytes.Buffer
		if err := privacyPage.Execute(&b, data); err != nil {
			http.Error(w, "terjadi kesalahan di server", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b.Bytes())
	}
}
