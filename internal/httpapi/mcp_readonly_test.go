package httpapi_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fardannozami/siar/internal/store"
)

func TestMCPReadOnlyToken(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	var tok apiToken
	e.call(e.c, "POST", "/api/tokens", map[string]any{"name": "Analis", "read_only": true, "password": "rahasia-sekali"}, 201, &tok)
	full, read := e.mcp(e.token(e.c).Token), e.mcp(tok.Token)

	names := func(cs *mcp.ClientSession) (out []string) {
		res, err := cs.ListTools(t.Context(), nil)
		must(t, err)
		for _, x := range res.Tools {
			out = append(out, x.Name)
		}
		return out
	}
	// Daftar tetap: alat baru harus diputuskan dengan sadar boleh dibaca atau tidak.
	want := []string{"compare_posts", "get_account_metrics", "get_post", "get_post_metrics", "list_auto_replies",
		"list_channels", "list_comments", "list_media", "list_platform_posts", "list_posts"}
	got := names(read)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("alat token hanya baca: %v", got)
	}
	if !strings.Contains(read.InitializeResult().Instructions, "hanya bisa membaca") || strings.Contains(full.InitializeResult().Instructions, "hanya bisa membaca") {
		t.Fatal("petunjuk akses salah")
	}
	e.use(read, "list_channels", nil, "", nil)
	// Memanggil langsung alat yang tidak ditampilkan juga harus ditolak.
	for _, name := range names(full) {
		if slices.Contains(want, name) {
			continue
		}
		res, err := read.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{
			"mode": "draft", "content": "x", "channel_id": ch.ID, "post_id": "x", "target_id": "x", "rule_id": "x", "media_id": "x", "comment_id": "x"}})
		if err == nil && !res.IsError || err != nil && !strings.Contains(err.Error(), "unknown tool") {
			t.Errorf("%s tidak ditolak: %v %+v", name, err, res)
		}
	}
	var ps []store.Post
	e.call(e.c, "GET", "/api/posts?from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", nil, 200, &ps)
	if len(ps) != 0 {
		t.Fatalf("token hanya baca membuat post: %+v", ps)
	}
	var list []store.APIToken
	e.call(e.c, "GET", "/api/tokens", nil, 200, &list)
	if len(list) != 2 || !list[0].ReadOnly || list[1].ReadOnly {
		t.Fatalf("%+v", list)
	}
}
