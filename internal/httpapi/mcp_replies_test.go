package httpapi_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
)

// tanpaIzin meniru akun yang belum memberi izin komentar.
type tanpaIzin struct{ *inbox }

// tersembunyi meniru Meta yang menghitung komentar tanpa membagikan isinya.
type tersembunyi struct{ *inbox }

func (tersembunyi) Comments(context.Context, provider.Token, string, time.Time) ([]provider.Comment, error) {
	return nil, nil
}

func (tanpaIzin) CanReply(string) bool { return false }

func TestMCPComments(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	in := &inbox{fail: func(id string) error {
		switch id {
		case "putus":
			return errors.New("koneksi terputus")
		case "batas":
			return &provider.Error{Kind: provider.Transient, Status: 400, Msg: "terlalu cepat"}
		}
		return nil
	}}
	now := time.Now().Add(-time.Minute)
	in.add("tua", "tono", "halo", now.AddDate(0, 0, -8))
	in.add("c1", "budi", "berapa harganya?", now)
	in.add("c2", "demo", "makasih semua", now) // akun sendiri
	in.add("putus", "a1", "x", now)
	in.add("batas", "a2", "y", now)
	*e.reg = *provider.NewRegistry(in)
	cs := e.mcp(e.token(e.c).Token)
	other := e.mcp(e.token(e.newUser()).Token)

	args := func(id string, kv ...string) map[string]any {
		m := map[string]any{"channel_id": ch.ID, "media_id": "m1", "comment_id": id}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	var posts struct {
		Posts []struct {
			ID       string `json:"media_id"`
			Comments int
		}
	}
	e.use(cs, "list_platform_posts", map[string]any{"channel_id": ch.ID}, "", &posts)
	if len(posts.Posts) != 2 || posts.Posts[0].ID != "m1" || posts.Posts[0].Comments != 5 {
		t.Fatalf("%+v", posts)
	}
	e.use(other, "list_platform_posts", map[string]any{"channel_id": ch.ID}, "tidak ditemukan", nil)
	e.use(other, "list_comments", map[string]any{"channel_id": ch.ID, "media_id": "m1"}, "tidak ditemukan", nil)
	e.use(other, "reply_comment", args("c1", "comment_reply", "hai"), "tidak ditemukan", nil)

	var hidden struct{ Note string }
	type result struct {
		Status, Error string
		Replied       bool
		DMSent        bool `json:"dm_sent"`
	}
	unanswered := func() (ids []string) {
		var out struct {
			Comments []struct {
				ID string `json:"comment_id"`
			}
		}
		e.use(cs, "list_comments", map[string]any{"channel_id": ch.ID, "media_id": "m1", "unanswered": true}, "", &out)
		for _, c := range out.Comments {
			ids = append(ids, c.ID)
		}
		return ids
	}
	if got := unanswered(); !slices.Equal(got, []string{"batas", "putus", "c1", "tua"}) {
		t.Fatalf("belum dibalas: %v", got)
	}

	e.use(cs, "reply_comment", args("c1", "comment_reply", " "), "isi comment_reply", nil)
	e.use(cs, "reply_comment", args("salah", "comment_reply", "hai"), "komentar tidak ditemukan", nil)
	e.use(cs, "reply_comment", args("tua", "dm_text", "hai"), "7 hari", nil)
	e.use(cs, "reply_comment", args("c2", "dm_text", "hai"), "sendiri", nil)

	// Balas dulu, DM menyusul; bagian yang sudah terkirim tidak bisa diulang.
	var r result
	e.use(cs, "reply_comment", args("c1", "comment_reply", "Hai {username}"), "", &r)
	if r.Status != "sent" || !r.Replied || r.DMSent {
		t.Fatalf("%+v", r)
	}
	e.use(cs, "reply_comment", args("c1", "comment_reply", "lagi", "dm_text", "lagi"), "sudah dibalas", nil)
	e.use(cs, "reply_comment", args("c1", "dm_text", "Rp10.000"), "", &r)
	if r.Status != "sent" || !r.Replied || !r.DMSent {
		t.Fatalf("%+v", r)
	}
	// Permintaan bersamaan hanya mengirim sekali.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, _ = cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "reply_comment", Arguments: args("tua", "comment_reply", "halo juga")})
		})
	}
	wg.Wait()

	// Kegagalan jelas boleh dicoba lagi; yang meragukan tidak.
	for range 2 {
		e.use(cs, "reply_comment", args("batas", "comment_reply", "z"), "", &r)
		if r.Status != "failed" || r.Error == "" {
			t.Fatalf("%+v", r)
		}
	}
	e.use(cs, "reply_comment", args("putus", "comment_reply", "z"), "", &r)
	if r.Status != "uncertain" {
		t.Fatalf("%+v", r)
	}
	e.use(cs, "reply_comment", args("putus", "comment_reply", "z"), "perlu dicek", nil)
	if !slices.Equal(in.replies, []string{"c1:Hai @budi", "tua:halo juga"}) || !slices.Equal(in.dms, []string{"c1:Rp10.000"}) {
		t.Fatalf("balasan %q, dm %q", in.replies, in.dms)
	}
	if got := unanswered(); len(got) != 0 {
		t.Fatalf("belum dibalas: %v", got)
	}

	*e.reg = *provider.NewRegistry(tersembunyi{in})
	e.use(cs, "list_comments", map[string]any{"channel_id": ch.ID, "media_id": "m1"}, "", &hidden)
	if hidden.Note == "" {
		t.Fatal("komentar tersembunyi tidak dijelaskan")
	}
	*e.reg = *provider.NewRegistry(tanpaIzin{in})
	e.use(cs, "list_comments", map[string]any{"channel_id": ch.ID, "media_id": "m1"}, "/replies", nil)
	e.use(cs, "reply_comment", args("c1", "comment_reply", "x"), "belum memberi izin", nil)
}

func TestMCPAutoReplies(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	in := &inbox{}
	*e.reg = *provider.NewRegistry(in)
	cs := e.mcp(e.token(e.c).Token)
	other := e.mcp(e.token(e.newUser()).Token)

	type rule struct {
		ID       string `json:"rule_id"`
		Match    string
		Keywords []string
		MediaID  string `json:"media_id"`
		DMText   string `json:"dm_text"`
		Enabled  bool
	}
	base := map[string]any{"channel_id": ch.ID, "keywords": []string{"link"}, "dm_text": "Ini tautannya"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{k: v}
		for k, v := range base {
			if _, ok := m[k]; !ok {
				m[k] = v
			}
		}
		return m
	}
	e.use(cs, "save_auto_reply", with("keywords", []string{}), "kata kunci", nil)
	e.use(cs, "save_auto_reply", with("media_id", "takada"), "post tidak ditemukan", nil)
	e.use(other, "save_auto_reply", base, "tidak ditemukan", nil)
	var r rule
	e.use(cs, "save_auto_reply", with("media_id", "m1"), "", &r)
	if r.Match != "word" || !r.Enabled || r.MediaID != "m1" {
		t.Fatalf("%+v", r)
	}
	id := r.ID
	e.use(cs, "save_auto_reply", map[string]any{"rule_id": id, "enabled": false}, "", &r)
	if r.Enabled || r.DMText != "Ini tautannya" || !slices.Equal(r.Keywords, []string{"link"}) || r.MediaID != "m1" {
		t.Fatalf("bagian lain ikut berubah: %+v", r)
	}
	e.use(other, "save_auto_reply", map[string]any{"rule_id": id, "enabled": true}, "tidak ditemukan", nil)
	e.use(other, "delete_auto_reply", map[string]any{"rule_id": id}, "tidak ditemukan", nil)
	e.use(cs, "save_auto_reply", map[string]any{"rule_id": id, "enabled": true, "media_id": ""}, "", &r)

	// Komentar yang dibalas langsung tidak dibalas lagi oleh aturan.
	var rs []store.AutoReply
	e.call(e.c, "GET", "/api/auto-replies", nil, 200, &rs)
	at := rs[0].ActiveSince.Add(time.Second)
	in.add("c1", "budi", "minta link", at)
	in.add("c2", "sari", "link kak", at)
	e.use(cs, "reply_comment", map[string]any{"channel_id": ch.ID, "media_id": "m1", "comment_id": "c1", "comment_reply": "Sebentar ya"}, "", nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&worker.Worker{Store: e.st, Library: e.lib, Providers: provider.NewRegistry(in), Slots: 1, Interval: time.Hour, ReplyInterval: 30 * time.Millisecond}).Run(ctx)
	}()
	var out struct {
		Rules   []rule
		History []struct {
			Author, Status string
			DMSent         bool `json:"dm_sent"`
		}
	}
	for range 60 {
		e.use(cs, "list_auto_replies", nil, "", &out)
		if len(out.History) == 2 && out.History[0].Status == "sent" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done
	if len(out.Rules) != 1 || len(out.History) != 2 || out.History[0].Author != "sari" || !out.History[0].DMSent || out.History[1].DMSent {
		t.Fatalf("%+v", out)
	}
	if !slices.Equal(in.dms, []string{"c2:Ini tautannya"}) || !slices.Equal(in.replies, []string{"c1:Sebentar ya"}) {
		t.Fatalf("balasan %q, dm %q", in.replies, in.dms)
	}
	e.use(cs, "delete_auto_reply", map[string]any{"rule_id": id}, "", nil)
}
