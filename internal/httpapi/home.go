package httpapi

import (
	"bytes"
	_ "embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed home.html
var homeHTML string

var homePage = template.Must(template.New("home").Parse(homeHTML))

type homeData struct {
	EN, Registration bool
	Email, URL, Font string
}

func (d homeData) T(id, en string) string {
	if d.EN {
		return en
	}
	return id
}

// home menyajikan beranda publik untuk pengunjung yang belum masuk, tanpa JavaScript supaya bisa
// dibaca pemeriksa dari platform. Server tanpa CONTACT_EMAIL langsung menampilkan aplikasi.
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "Cookie, Accept-Language")
	if s.Config.ContactEmail == "" {
		s.spa(w, r)
		return
	}
	if _, err := s.user(r); err == nil {
		s.spa(w, r)
		return
	}
	d := homeData{EN: english(r), Registration: s.Config.AllowRegistration, Email: s.Config.ContactEmail, URL: s.Config.PublicURL}
	if s.Web != nil { // nama berkasnya mengandung hash
		if f, _ := fs.Glob(s.Web, "assets/inter-latin-wght-normal-*.woff2"); len(f) > 0 {
			d.Font = "/" + f[0]
		}
	}
	var b bytes.Buffer
	if err := homePage.Execute(&b, d); err != nil {
		http.Error(w, "terjadi kesalahan di server", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b.Bytes())
}

// english: pilihan pengunjung lebih dulu, lalu bahasa utama browsernya.
func english(r *http.Request) bool {
	switch r.URL.Query().Get("lang") {
	case "id":
		return false
	case "en":
		return true
	}
	first, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	return !strings.HasPrefix(strings.ToLower(strings.TrimSpace(first)), "id")
}
