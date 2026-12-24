package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fardannozami/siar/internal/config"
)

func TestPrivacyPages(t *testing.T) {
	get := func(email, path string) (int, string) {
		s := &Server{Config: config.Config{PublicURL: "https://siar.test", ContactEmail: email}}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String()
	}
	for path, want := range map[string][]string{
		"/privacy":       {"Kebijakan privasi</h1>", "Privacy policy</h1>", `id="hapus-data"`, `id="delete-data"`, `href="mailto:kontak@siar.test?subject=Hapus%20data%20Siar"`},
		"/terms":         {"Ketentuan layanan</h1>", "Terms of service</h1>", `href="mailto:kontak@siar.test"`},
		"/data-deletion": {"Penghapusan data</h1>", "Data deletion</h1>", `href="mailto:kontak@siar.test?subject=Hapus%20data%20Siar"`},
	} {
		code, body := get("kontak@siar.test", path)
		if code != 200 {
			t.Fatalf("%s: status %d", path, code)
		}
		for _, v := range append(want, "Siar di siar.test", "</html>") {
			if !strings.Contains(body, v) {
				t.Errorf("%s: tidak memuat %q", path, v)
			}
		}
		if code, _ := get("", path); code != 404 {
			t.Errorf("%s tanpa CONTACT_EMAIL: status %d, ingin 404", path, code)
		}
	}
}
