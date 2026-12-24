package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/fardannozami/siar/internal/store"
)

func TestClaude(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Error("kunci tidak terkirim")
		}
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-opus-5-6","type":"model"}],"has_more":false}`))
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["output_config"] == nil || in["model"] != "claude-opus-5-6" {
			t.Errorf("%v", in)
		}
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"x","stop_reason":"end_turn","content":[{"type":"text","text":"{\"action\":\"reply\",\"text\":\"halo\",\"reason\":\"\"}"}],"usage":{}}`))
	}))
	defer ts.Close()
	c, err := New(store.AISettings{Provider: "claude", Key: "k", Model: "claude-opus-5-6"}, false, option.WithBaseURL(ts.URL))
	if err != nil {
		t.Fatal(err)
	}
	ms, err := c.Models(t.Context())
	if err != nil || Default("claude", ms) != "claude-opus-5-6" {
		t.Fatal(ms, err)
	}
	d, err := c.Reply(t.Context(), store.Persona{Learned: "santai"}, Comment{Author: "budi", Text: "hai"})
	if err != nil || d.Text != "halo" {
		t.Fatal(d, err)
	}
}

func TestPrivateAddress(t *testing.T) {
	for _, u := range []string{"https://127.0.0.1:1/v1", "https://[::1]:1", "https://10.0.0.1", "https://192.168.1.1", "https://169.254.169.254", "https://100.64.0.1", "https://localhost:1", "https://[64:ff9b::7f00:1]:1", "https://[2002:7f00:1::]:1"} {
		c, err := New(store.AISettings{Provider: "other", BaseURL: u}, false)
		if err != nil {
			t.Fatal(u, err)
		}
		if _, err = c.Models(t.Context()); err == nil || !strings.Contains(err.Error(), "internal") {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range []string{"http://contoh.com", "ftp://x", "contoh.com", "https://a:b@contoh.com"} {
		if _, err := New(store.AISettings{Provider: "other", BaseURL: u}, false); err == nil {
			t.Errorf("%s diterima", u)
		}
	}
}

func TestUnsafe(t *testing.T) {
	known := "Harga Rp10.000 di https://toko.id/buku, tanya @adminku atau 0274 555123"
	for text, ok := range map[string]bool{
		"makasih yaa @budi 🙌":               true,
		"cek https://toko.id/buku ya":       true,
		"cek toko.id/buku.":                 true,
		"tanya @adminku aja":                true,
		"wkwk...iya kak":                    true,
		"ok.siap kak, jam 7.30":             true,
		"daftar di https://jahat.example/x": false,
		"buka jahat.com":                    false,
		"follow @jahat ya":                  false,
		"follow @admin ya":                  false, // potongan dari @adminku
		"buka oko.id/buku":                  false, // potongan dari toko.id
		"cek toko.id/buku/bonus ya":         false,
		"klik promo-gratis.click":           false,
		"buka hadiah.ru/klaim":              false,
		"chat wa 0812-3456-7890 ya":         false,
		"hubungi +62 812 3456 7890":         false,
		"harganya Rp10.000 kak":             true,
		"tanya ke 0274-555123 ya":           true,
		"tanya ke 0274 555 123 ya":          true,
		"dari 2023 sampai 2026, 24/12/2026": true,
		"makasih kak.semoga lancar":         true,
		string(make([]byte, 700)):           false,
	} {
		if why := unsafe(text, "budi", known); (why == "") != ok {
			t.Errorf("%q: %q", text, why)
		}
	}
}
