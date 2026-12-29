package httpapi_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
)

func TestReplyDrafts(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	fake := &llm{}
	e.srv.Config.AILocal = true
	e.call(e.c, "PUT", "/api/ai", map[string]string{"provider": "other", "base_url": fake.serve(t), "key": "kunci-rahasia-1234", "model": "besar"}, 200, nil)
	in := &inbox{}
	*e.reg = *provider.NewRegistry(in)

	// Aturan teks tetap tidak punya mode persetujuan.
	var saved store.AutoReply
	e.call(e.c, "POST", "/api/auto-replies", store.AutoReply{ChannelID: ch.ID, Match: "word", Keywords: []string{"harga"}, CommentReplies: []string{"cek bio"}, AutoSend: true, Enabled: true}, 200, &saved)
	if saved.AutoSend {
		t.Fatalf("%+v", saved)
	}
	e.call(e.c, "POST", "/api/auto-replies", store.AutoReply{ChannelID: ch.ID, Match: "any", DMText: "halo {username}", AI: true, Enabled: true}, 200, &saved)
	if saved.AutoSend || !saved.AI {
		t.Fatalf("persetujuan harus jadi bawaan: %+v", saved)
	}
	at := saved.ActiveSince.Add(time.Second)
	for _, c := range [][2]string{{"c1", "keren"}, {"c2", "mantap"}, {"c3", "jelek"}, {"c4", "bagus"}, {"c5", "sip"}, {"c6", "berapa harga"}} {
		in.add(c[0], "u"+c[0], c[1], at)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&worker.Worker{Store: e.st, Library: e.lib, Providers: e.reg, Slots: 1, Interval: time.Hour, ReplyInterval: 30 * time.Millisecond, AILocal: true}).Run(ctx)
	}()
	var ds []store.ReplyDraft
	for range 100 {
		if e.call(e.c, "GET", "/api/auto-replies/drafts", nil, 200, &ds); len(ds) == 5 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond) // beberapa putaran lagi tidak boleh mengirim draf
	cancel()
	<-done
	got := map[string]store.ReplyDraft{}
	for _, d := range ds {
		got[strings.TrimPrefix(d.Author, "u")] = d
	}
	if len(got) != 5 || got["c1"].ReplyText != "makasih yaa @uc1" || got["c1"].DMText != "halo {username}" || got["c3"].ReplyText != "" || !strings.Contains(got["c3"].Note, "Hinaan") {
		t.Fatalf("%+v", ds)
	}
	if !slices.Equal(in.replies, []string{"c6:cek bio"}) || len(in.dms) != 0 {
		t.Fatalf("terkirim tanpa persetujuan: %q %q", in.replies, in.dms)
	}
	var n struct{ Count int }
	if e.call(e.c, "GET", "/api/auto-replies/drafts/count", nil, 200, &n); n.Count != 5 {
		t.Errorf("%+v", n)
	}
	logged := func() map[string]store.ReplyLog {
		var ls []store.ReplyLog
		e.call(e.c, "GET", "/api/auto-replies/log", nil, 200, &ls)
		out := map[string]store.ReplyLog{}
		for _, l := range ls {
			out[strings.TrimPrefix(l.Author, "u")] = l
		}
		return out
	}
	if l := logged(); len(l) != 1 {
		t.Errorf("draf muncul di riwayat: %+v", l)
	}
	path := func(c, act string) string { return "/api/auto-replies/drafts/" + got[c].ID + act }
	type body map[string]string

	// Pengguna lain tidak melihat atau menyentuhnya.
	other := e.newUser()
	e.call(other, "GET", "/api/auto-replies/drafts", nil, 200, &ds)
	if len(ds) != 0 {
		t.Errorf("draf bocor: %+v", ds)
	}
	e.call(other, "POST", path("c1", "/send"), body{"reply_text": "x"}, 404, nil)
	e.call(other, "POST", path("c1", "/rewrite"), nil, 404, nil)
	e.call(other, "DELETE", path("c1", ""), nil, 404, nil)

	// Asisten hanya bisa melihat.
	var rules struct {
		Drafts []struct{ Author, Reply string }
	}
	e.use(e.mcp(e.token(e.c).Token), "list_auto_replies", map[string]any{}, "", &rules)
	if len(rules.Drafts) != 5 {
		t.Errorf("%+v", rules)
	}

	var re struct {
		Text string `json:"reply_text"`
	}
	e.call(e.c, "POST", path("c1", "/rewrite"), nil, 200, &re)
	if re.Text != "versi lain" || !strings.Contains(fake.last(), "makasih yaa @uc1") {
		t.Errorf("%+v\n%s", re, fake.last())
	}

	// Ditekan berkali-kali bersamaan: tetap terkirim sekali, dengan teks yang diedit.
	e.call(e.c, "POST", path("c1", "/send"), body{"reply_text": " ", "dm_text": ""}, 422, nil)
	e.call(e.c, "POST", path("c1", "/send"), body{"reply_text": strings.Repeat("a", 1001)}, 422, nil)
	in.replies = nil
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			req := strings.NewReader(`{"reply_text":"suwun {username}","dm_text":"hai {username}"}`)
			if res, err := e.c.Post(e.base+path("c1", "/send"), "application/json", req); err == nil {
				res.Body.Close()
				if res.StatusCode != 200 && res.StatusCode != 409 {
					t.Errorf("status %d", res.StatusCode)
				}
			}
		})
	}
	wg.Wait()
	if !slices.Equal(in.replies, []string{"c1:suwun @uc1"}) || !slices.Equal(in.dms, []string{"c1:hai @uc1"}) {
		t.Fatalf("%q %q", in.replies, in.dms)
	}
	e.call(e.c, "POST", path("c1", "/send"), body{"reply_text": "lagi"}, 409, nil)
	e.call(e.c, "POST", path("c1", "/rewrite"), nil, 409, nil)
	e.call(e.c, "DELETE", path("c1", ""), nil, 409, nil)

	// Gagal sementara: kembali menunggu dan bisa dikirim lagi. Hasil tak pasti tidak diulang.
	var out struct{ Status, Error string }
	in.fail = func(string) error {
		return &provider.Error{Kind: provider.Transient, Status: 400, Msg: "terlalu cepat"}
	}
	e.call(e.c, "POST", path("c2", "/send"), body{"reply_text": "edit saya"}, 200, &out)
	d, err := e.st.GetDraft(t.Context(), e.userID(), got["c2"].ID)
	must(t, err)
	if out.Status != "failed" || d.ReplyText != "edit saya" || !strings.Contains(d.Note, "terlalu cepat") {
		t.Errorf("%+v %+v", out, d)
	}
	in.fail = nil
	e.call(e.c, "POST", path("c2", "/send"), body{"reply_text": "edit saya"}, 200, &out)
	in.fail = func(string) error { return context.DeadlineExceeded }
	e.call(e.c, "POST", path("c4", "/send"), body{"reply_text": "ragu"}, 200, nil)
	e.call(e.c, "POST", path("c4", "/send"), body{"reply_text": "ragu"}, 409, nil)

	e.call(e.c, "DELETE", path("c3", ""), nil, 200, nil)
	l := logged()
	for c, want := range map[string]string{"c1": "sent", "c2": "sent", "c3": "dismissed", "c4": "uncertain", "c6": "sent"} {
		if l[c].Status != want {
			t.Errorf("%s: %+v, ingin %s", c, l[c], want)
		}
	}

	// Draf lama ditutup, yang baru tetap.
	must(t, e.st.ExpireReplies(t.Context()))
	if e.call(e.c, "GET", "/api/auto-replies/drafts/count", nil, 200, &n); n.Count != 1 {
		t.Errorf("%+v", n)
	}
	e.age(got["c5"].ID)
	must(t, e.st.ExpireReplies(t.Context()))
	if e.call(e.c, "GET", "/api/auto-replies/drafts/count", nil, 200, &n); n.Count != 0 || logged()["c5"].Status != "expired" {
		t.Errorf("%+v %+v", n, logged()["c5"])
	}
}

func (e *env) userID() string {
	var u store.User
	e.call(e.c, "GET", "/api/me", nil, 200, &u)
	return u.ID
}

// age memundurkan waktu sebuah draf melewati batas kedaluwarsa.
func (e *env) age(id string) {
	db, err := pgx.Connect(e.t.Context(), os.Getenv("TEST_DATABASE_URL"))
	must(e.t, err)
	defer db.Close(context.Background())
	_, err = db.Exec(e.t.Context(), "UPDATE "+e.schema+".auto_reply_log SET created_at = now() - interval '8 days' WHERE id = $1", id)
	must(e.t, err)
}
