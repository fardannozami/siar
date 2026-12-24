package httpapi_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
)

// inbox meniru platform dengan komentar dan balasan yang tercatat.
type inbox struct {
	provider.Demo
	mu       sync.Mutex
	comments []provider.Comment
	replies  []string
	dms      []string
	fail     func(commentID string) error
}

func (i *inbox) RecentMedia(context.Context, provider.Token) ([]provider.MediaItem, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return []provider.MediaItem{{ID: "m1", Comments: len(i.comments)}, {ID: "kosong"}}, nil
}

func (i *inbox) Comments(_ context.Context, _ provider.Token, media string, _ time.Time) ([]provider.Comment, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if media != "m1" {
		return nil, nil
	}
	out := slices.Clone(i.comments)
	slices.Reverse(out)
	return out, nil
}

func (i *inbox) ReplyComment(_ context.Context, _ provider.Token, id, text string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.fail != nil {
		if err := i.fail(id); err != nil {
			return err
		}
	}
	i.replies = append(i.replies, id+":"+text)
	return nil
}

func (i *inbox) DirectMessage(_ context.Context, _ provider.Token, _, id, text string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.dms = append(i.dms, id+":"+text)
	return nil
}

func (i *inbox) add(id, user, text string, at time.Time) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.comments = append(i.comments, provider.Comment{ID: id, Text: text, Username: user, CreatedAt: at})
}

func TestAutoReply(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	in := &inbox{fail: func(id string) error {
		switch id {
		case "tolak":
			return &provider.Error{Kind: provider.Permanent, Status: 400, Msg: "ditolak"}
		case "putus":
			return errors.New("koneksi terputus")
		case "batas":
			return &provider.Error{Kind: provider.Transient, Status: 400, Msg: "terlalu cepat"}
		}
		return nil
	}}
	in.add("lama", "tono", "link", time.Now().Add(-time.Hour))

	rule := store.AutoReply{ChannelID: ch.ID, Match: "word", Keywords: []string{" link ", "LINK", "link"}, CommentReplies: []string{"Cek DM ya {username}"}, DMText: "Ini tautannya", Enabled: true}
	bad := rule
	bad.Keywords = nil
	e.call(e.c, "POST", "/api/auto-replies", bad, 422, nil)
	bad = rule
	bad.CommentReplies, bad.DMText = nil, " "
	e.call(e.c, "POST", "/api/auto-replies", bad, 422, nil)
	e.call(e.newUser(), "POST", "/api/auto-replies", rule, 404, nil)
	var saved store.AutoReply
	e.call(e.c, "POST", "/api/auto-replies", rule, 200, &saved)
	if len(saved.Keywords) != 2 {
		t.Fatalf("kata kunci tidak dirapikan: %q", saved.Keywords)
	}

	fresh := saved.ActiveSince.Add(time.Second)
	in.add("c1", "budi", "minta LINK dong", fresh)
	in.add("c2", "budi", "link lagi", fresh) // orang yang sama
	in.add("c3", "sari", "bagus", fresh)
	in.add("c4", "demo", "link", fresh) // akun sendiri
	in.add("tolak", "a1", "link", fresh)
	in.add("putus", "a2", "link", fresh)
	in.add("batas", "a3", "link", fresh)

	run := func() (stop func()) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			(&worker.Worker{Store: e.st, Library: e.lib, Providers: provider.NewRegistry(in), Slots: 1, Interval: time.Hour, ReplyInterval: 30 * time.Millisecond}).Run(ctx)
		}()
		return func() { cancel(); <-done }
	}
	stop := run()
	logs := func(n int) map[string]store.ReplyLog {
		t.Helper()
		var ls []store.ReplyLog
		out := map[string]store.ReplyLog{}
		for range 60 {
			e.call(e.c, "GET", "/api/auto-replies/log", nil, 200, &ls)
			if len(ls) >= n && !slices.ContainsFunc(ls, func(l store.ReplyLog) bool { return l.Status == "sending" }) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		for _, l := range ls {
			out[l.Author] = l
		}
		if len(ls) != n {
			t.Fatalf("log %d, ingin %d: %+v", len(ls), n, ls)
		}
		return out
	}
	got := logs(4)
	for who, want := range map[string]string{"budi": "sent", "a1": "failed", "a2": "uncertain", "a3": "retry"} {
		if got[who].Status != want {
			t.Errorf("%s: %+v, ingin %s", who, got[who], want)
		}
	}
	// Worker baru (server dimulai ulang) tidak boleh membalas ulang.
	stop()
	stop = run()
	time.Sleep(200 * time.Millisecond)
	in.mu.Lock()
	if !slices.Equal(in.replies, []string{"c1:Cek DM ya @budi"}) || len(in.dms) != 4 || in.dms[0] != "c1:Ini tautannya" {
		t.Errorf("balasan %q, dm %q", in.replies, in.dms)
	}
	in.mu.Unlock()

	// Aturan yang dimatikan berhenti membalas; menyala lagi tidak mengejar yang terlewat.
	saved.Enabled = false
	e.call(e.c, "PUT", "/api/auto-replies/"+saved.ID, saved, 200, nil)
	time.Sleep(100 * time.Millisecond)
	in.add("c5", "dewi", "link", time.Now().Add(-time.Minute))
	time.Sleep(150 * time.Millisecond)
	saved.Enabled = true
	e.call(e.c, "PUT", "/api/auto-replies/"+saved.ID, saved, 200, &saved)
	in.add("c6", "rina", "LINK", saved.ActiveSince)
	if l := logs(5); l["rina"].Status != "sent" || l["dewi"].ID != "" {
		t.Errorf("%+v", l)
	}
	stop()

	e.call(e.newUser(), "DELETE", "/api/auto-replies/"+saved.ID, nil, 404, nil)
	e.call(e.c, "DELETE", "/api/auto-replies/"+saved.ID, nil, 200, nil)
	logs(5) // riwayat tetap ada, jadi aturan baru tidak membalas komentar yang sama
}

// tanpaDM meniru platform yang tidak menyediakan DM untuk aplikasi.
type tanpaDM struct {
	provider.Provider
	provider.Replier
}

func (tanpaDM) ReplyLimits() provider.ReplyLimits { return provider.ReplyLimits{Text: 10} }

func TestRepliesWithoutDM(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	in := &inbox{}
	in.add("c1", "budi", "mau", time.Now().Add(-time.Minute))
	*e.reg = *provider.NewRegistry(tanpaDM{in, in})

	var cs []store.Channel
	e.call(e.c, "GET", "/api/channels", nil, 200, &cs)
	if cs[0].DM || cs[0].ReplyMax != 10 || cs[0].Replies != "ready" {
		t.Fatalf("%+v", cs[0])
	}
	rule := store.AutoReply{ChannelID: ch.ID, Match: "word", Keywords: []string{"mau"}, CommentReplies: []string{"siap"}, DMText: "halo", Enabled: true}
	e.call(e.c, "POST", "/api/auto-replies", rule, 422, nil)
	rule.DMText, rule.CommentReplies = "", []string{"lebih dari sepuluh"}
	e.call(e.c, "POST", "/api/auto-replies", rule, 422, nil)
	rule.CommentReplies = []string{"siap"}
	e.call(e.c, "POST", "/api/auto-replies", rule, 200, nil)

	mc := e.mcp(e.token(e.c).Token)
	args := map[string]any{"channel_id": ch.ID, "media_id": "m1", "comment_id": "c1", "dm_text": "halo"}
	e.use(mc, "reply_comment", args, "tidak menyediakan DM", nil)
	delete(args, "dm_text")
	args["comment_reply"] = "lebih dari sepuluh"
	e.use(mc, "reply_comment", args, "maksimal 10", nil)
	args["comment_reply"] = "siap"
	e.use(mc, "reply_comment", args, "", nil)
	if len(in.replies) != 1 || len(in.dms) != 0 {
		t.Fatalf("%v %v", in.replies, in.dms)
	}
}
