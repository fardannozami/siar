package httpapi_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fardannozami/siar/internal/store"
)

// bearer meniru klien di balik tunnel: token di header dan Host domain publik.
type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	r.Host = "siar.example.com"
	return http.DefaultTransport.RoundTrip(r)
}

type apiToken struct{ ID, Token string }

func (e *env) token(c *http.Client) (t apiToken) {
	e.t.Helper()
	e.call(c, "POST", "/api/tokens", map[string]string{"name": "Claude", "password": "rahasia-sekali"}, 201, &t)
	return t
}

func (e *env) mcp(token string) *mcp.ClientSession {
	e.t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "uji", Version: "1"}, nil).Connect(e.t.Context(),
		&mcp.StreamableClientTransport{Endpoint: e.base + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}, DisableStandaloneSSE: true}, nil)
	must(e.t, err)
	e.t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// use memanggil alat; wantErr kosong berarti harus berhasil.
func (e *env) use(cs *mcp.ClientSession, name string, args map[string]any, wantErr string, out any) {
	e.t.Helper()
	res, err := cs.CallTool(e.t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	must(e.t, err)
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError != (wantErr != "") || !strings.Contains(text, wantErr) {
		e.t.Fatalf("%s: error=%v (ingin %q): %s", name, res.IsError, wantErr, text)
	}
	if out != nil {
		must(e.t, json.Unmarshal([]byte(text), out))
	}
}

type mcpPost struct {
	ID, Content string
	ScheduledAt time.Time `json:"scheduled_at"`
	Targets     []struct {
		ID, Status string
		Settings   map[string]any
	}
	Media []struct{ ID string }
}

func TestMCPLifecycle(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	cs := e.mcp(e.token(e.c).Token)

	tools, err := cs.ListTools(t.Context(), nil)
	must(t, err)
	var names []string
	for _, x := range tools.Tools {
		names = append(names, x.Name)
	}
	for _, want := range []string{"list_channels", "create_post", "update_post", "request_media_upload"} {
		if !slices.Contains(names, want) {
			t.Fatalf("alat %s tidak ada: %v", want, names)
		}
	}

	var chans struct{ Channels []struct{ ID string } }
	e.use(cs, "list_channels", nil, "", &chans)
	if len(chans.Channels) != 1 || chans.Channels[0].ID != ch.ID {
		t.Fatalf("%+v", chans)
	}

	// Unggah lewat URL sementara, tanpa cookie maupun token.
	var up struct{ URL string }
	e.use(cs, "request_media_upload", nil, "", &up)
	send := func(url string) (m store.Media, status int) {
		var img, buf bytes.Buffer
		must(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 20, 10))))
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "a.png")
		_, _ = fw.Write(img.Bytes())
		mw.Close()
		res, err := http.Post(url, mw.FormDataContentType(), &buf)
		must(t, err)
		defer res.Body.Close()
		_ = json.NewDecoder(res.Body).Decode(&m)
		return m, res.StatusCode
	}
	media, status := send(up.URL)
	if status != 201 {
		t.Fatalf("unggah: %d", status)
	}
	if _, status := send(up.URL + "x"); status != 403 {
		t.Fatalf("tanda tangan palsu: %d", status)
	}

	target := []any{map[string]any{"channel_id": ch.ID, "settings": map[string]any{"type": "post"}}}
	future := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	e.use(cs, "create_post", map[string]any{"mode": "schedule", "content": "x", "targets": target, "scheduled_at": "2020-01-01T00:00:00Z"}, "akan datang", nil)
	e.use(cs, "create_post", map[string]any{"mode": "schedule", "content": "x", "targets": target, "scheduled_at": "besok"}, "RFC 3339", nil)
	e.use(cs, "create_post", map[string]any{"mode": "now", "content": "x"}, "pilih minimal satu kanal", nil)

	var p mcpPost
	e.use(cs, "create_post", map[string]any{"mode": "draft", "content": "awal", "targets": target, "media_ids": []string{media.ID}}, "", &p)
	if p.Targets[0].Status != "draft" {
		t.Fatalf("%+v", p)
	}
	e.use(cs, "update_post", map[string]any{"post_id": p.ID, "mode": "schedule", "scheduled_at": future.Format(time.RFC3339)}, "", &p)
	e.use(cs, "update_post", map[string]any{"post_id": p.ID, "content": "baru"}, "", &p)
	if p.Content != "baru" || p.Targets[0].Status != "scheduled" || p.Targets[0].Settings["type"] != "post" || len(p.Media) != 1 || !p.ScheduledAt.Equal(future) {
		t.Fatalf("ubah sebagian menghilangkan data: %+v", p)
	}
	var found struct{ Posts []mcpPost }
	e.use(cs, "list_posts", map[string]any{"status": "scheduled"}, "", &found)
	if len(found.Posts) != 1 {
		t.Fatalf("%+v", found)
	}
	e.use(cs, "delete_post", map[string]any{"post_id": p.ID}, "", nil)
	e.use(cs, "get_post", map[string]any{"post_id": p.ID}, "tidak ditemukan", nil)

	e.runWorker()
	e.use(cs, "create_post", map[string]any{"mode": "now", "content": "langsung", "targets": target}, "", &p)
	e.await(p.ID, "published")
	e.use(cs, "update_post", map[string]any{"post_id": p.ID, "content": "terlambat"}, "sudah diproses", nil)
}

func TestMCPAccess(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	p := e.post(e.c, ch.ID, time.Now().Add(time.Hour))

	other := e.newUser()
	tok := e.token(other)
	cs := e.mcp(tok.Token)
	e.use(cs, "get_post", map[string]any{"post_id": p.ID}, "tidak ditemukan", nil)
	e.use(cs, "delete_post", map[string]any{"post_id": p.ID}, "tidak ditemukan", nil)
	e.use(cs, "create_post", map[string]any{"mode": "now", "content": "x", "targets": []any{map[string]any{"channel_id": ch.ID}}}, "tidak ditemukan", nil)

	e.call(e.c, "DELETE", "/api/tokens/"+tok.ID, nil, 404, nil) // token milik orang lain
	try := func(auth string) int {
		req, _ := http.NewRequest("POST", e.base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", auth)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		res.Body.Close()
		return res.StatusCode
	}
	if s := try("Bearer " + tok.Token); s != 200 {
		t.Fatalf("token sah: %d", s)
	}
	e.call(other, "DELETE", "/api/tokens/"+tok.ID, nil, 200, nil)
	for _, a := range []string{"", "Bearer ", "Bearer salah", "Bearer " + tok.Token} {
		if s := try(a); s != 401 {
			t.Errorf("%q: %d, ingin 401", a, s)
		}
	}
	e.call(http.DefaultClient, "GET", "/.well-known/oauth-protected-resource", nil, 404, nil)
	// Token akses hanya untuk MCP, bukan untuk membuat token baru lewat API web.
	req, _ := http.NewRequest("GET", e.base+"/api/tokens", nil)
	req.Header.Set("Authorization", "Bearer "+e.token(other).Token)
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Errorf("API web menerima token: %d", res.StatusCode)
	}
}
