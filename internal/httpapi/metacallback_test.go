package httpapi_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

func signed(secret, payload string) string {
	p := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(p))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) + "." + p
}

func TestMetaCallbacks(t *testing.T) {
	e := newEnv(t)
	e.srv.Config.ContactEmail = "kontak@siar.test"
	e.srv.Providers = provider.NewRegistry(e.demo, provider.NewInstagram("1", "rahasia-ig", "", "v1"), provider.NewThreads("2", "rahasia-meta", ""))
	demo := e.connect(e.c)
	var u store.User
	e.call(e.c, "GET", "/api/me", nil, 200, &u)
	add := func(id, scoped string) string {
		must(t, e.st.UpsertChannels(t.Context(), u.ID, "threads", provider.Token{Access: "t", Subject: scoped}, []provider.Account{{ExternalID: id, Name: id}}))
		var cs []store.Channel
		e.call(e.c, "GET", "/api/channels", nil, 200, &cs)
		return cs[len(cs)-1].ID
	}
	send := func(path, sr string, want int) (out map[string]any) {
		t.Helper()
		res, err := http.PostForm(e.base+path, url.Values{"signed_request": {sr}})
		must(t, err)
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: %d, ingin %d", path, res.StatusCode, want)
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out
	}
	count := func(want int) {
		t.Helper()
		var cs []store.Channel
		if e.call(e.c, "GET", "/api/channels", nil, 200, &cs); len(cs) != want {
			t.Fatalf("kanal %d, ingin %d", len(cs), want)
		}
	}
	status := func(link string) string {
		res, err := http.Get(link)
		must(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	const del, off = "/api/oauth/threads/delete", "/api/oauth/threads/deauthorize"
	body := `{"algorithm":"HMAC-SHA256","issued_at":1,"user_id":"222"}`
	a := add("111", "222")
	at := time.Now().Add(time.Hour)
	only := e.post(e.c, a, at)
	var both store.Post
	e.call(e.c, "POST", "/api/posts", store.PostInput{Content: "dua", ScheduledAt: at, Targets: []store.TargetInput{{ChannelID: a}, {ChannelID: demo.ID}}}, 200, &both)

	for _, bad := range []string{"", "x", signed("salah", body), signed("rahasia-ig", body), signed("rahasia-meta", `{"algorithm":"none","user_id":"222"}`), signed("rahasia-meta", `{"algorithm":"HMAC-SHA256"}`)} {
		send(del, bad, 400)
		send(off, bad, 400)
	}
	send("/api/oauth/demo/delete", signed("", body), 404)
	send("/api/oauth/instagram/delete", signed("rahasia-ig", body), 200) // ID sama di platform lain
	count(2)

	send(off, signed("rahasia-meta", body), 200)
	count(1)
	var p store.Post
	if e.call(e.c, "GET", "/api/posts/"+only.ID, nil, 200, &p); p.Targets[0].Status != "failed" {
		t.Fatalf("post terjadwal: %+v", p.Targets)
	}
	out := send(del, signed("rahasia-meta", body), 200)
	link, _ := out["url"].(string)
	if !strings.HasSuffix(link, "/data-deletion?id="+out["confirmation_code"].(string)) {
		t.Fatalf("jawaban: %v", out)
	}
	link = e.base + link[strings.Index(link, "/data-deletion"):]
	if h := status(link); !strings.Contains(h, "selesai pada") || !strings.Contains(h, "completed at") {
		t.Fatal("status selesai tidak tampil")
	}
	e.call(e.c, "GET", "/api/posts/"+only.ID, nil, 404, nil)
	if e.call(e.c, "GET", "/api/posts/"+both.ID, nil, 200, &both); len(both.Targets) != 1 {
		t.Fatalf("target tersisa: %+v", both.Targets)
	}
	out = send(del, signed("rahasia-meta", body), 200) // sudah tidak ada
	if h := status(e.base + "/data-deletion?id=" + out["confirmation_code"].(string)); !strings.Contains(h, "tidak ada data akun terhubung") {
		t.Fatal("status tidak ditemukan tidak tampil")
	}
	if h := status(e.base + "/data-deletion?id=ngawur"); !strings.Contains(h, "kode ini tidak dikenal") {
		t.Fatal("kode asing")
	}
	count(1)
}
