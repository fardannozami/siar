package httpapi_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHome(t *testing.T) {
	e := newEnv(t)
	get := func(c *http.Client, path, lang string) string {
		t.Helper()
		req, _ := http.NewRequest("GET", e.base+path, nil)
		req.Header.Set("Accept-Language", lang)
		res, err := c.Do(req)
		must(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return string(b)
	}
	guest := &http.Client{}
	if got := get(guest, "/", "id"); got != "<app>" {
		t.Fatal("tanpa CONTACT_EMAIL harus langsung ke aplikasi", got)
	}
	e.srv.Config.ContactEmail = "kontak@siar.test"
	for _, c := range []struct{ path, lang, want string }{
		{"/", "id-ID,id;q=0.9,en;q=0.8", "Tulis sekali"},
		{"/", "en-US,en;q=0.9,id;q=0.8", "Write once"},
		{"/", "", "Write once"},
		{"/?lang=id", "en-US", "Tulis sekali"},
		{"/?lang=en", "id", "Write once"},
	} {
		body := get(guest, c.path, c.lang)
		for _, v := range []string{c.want, `href="/login"`, `href="/terms`, `href="/privacy`, "mailto:kontak@siar.test", "</html>"} {
			if !strings.Contains(body, v) {
				t.Errorf("%s (%s): tidak memuat %q", c.path, c.lang, v)
			}
		}
		if strings.Contains(body, "ZgotmplZ") {
			t.Error("template menolak sebuah nilai")
		}
	}
	if got := get(e.c, "/", "id"); got != "<app>" {
		t.Fatal("pengguna yang sudah masuk harus melihat aplikasi", got)
	}
	if got := get(guest, "/login", "id"); got != "<app>" {
		t.Fatal(got)
	}
}
