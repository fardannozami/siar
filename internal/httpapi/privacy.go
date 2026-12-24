package httpapi

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
)

//go:embed privacy.html
var privacyHTML string

var privacyPage = template.Must(template.New("privacy").Parse(privacyHTML))

// privacy menyajikan kebijakan privasi atau petunjuk penghapusan data tanpa
// login dan tanpa JavaScript, supaya bisa dibaca pemeriksa dari platform.
func (s *Server) privacy(deletion bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Config.ContactEmail == "" {
			http.Error(w, "Halaman ini belum tersedia: CONTACT_EMAIL belum diisi.", http.StatusNotFound)
			return
		}
		host := s.Config.PublicURL
		if u, err := url.Parse(host); err == nil {
			host = u.Host
		}
		var b bytes.Buffer
		if err := privacyPage.Execute(&b, map[string]any{"Email": s.Config.ContactEmail, "Host": host, "Deletion": deletion}); err != nil {
			http.Error(w, "terjadi kesalahan di server", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b.Bytes())
	}
}
