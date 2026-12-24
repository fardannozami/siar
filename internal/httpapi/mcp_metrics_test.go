package httpapi_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fardannozami/siar/internal/provider"
)

type stats struct {
	provider.Demo
	posts  []provider.PostMetrics
	denied bool
	ranges [][2]time.Time
}

func (s *stats) CanMeasure(string) bool { return !s.denied }
func (s *stats) RecentMetrics(context.Context, provider.Token) ([]provider.PostMetrics, error) {
	return append([]provider.PostMetrics{}, s.posts...), nil
}
func (s *stats) PostMetrics(_ context.Context, _ provider.Token, id string) (provider.PostMetrics, error) {
	for _, p := range s.posts {
		if p.ID == id {
			return p, nil
		}
	}
	return provider.PostMetrics{}, &provider.Error{Kind: provider.Permanent, Status: 400, Msg: "tidak ada di Instagram"}
}
func (s *stats) AccountMetrics(_ context.Context, _ provider.Token, from, to time.Time) (provider.Metrics, error) {
	s.ranges = append(s.ranges, [2]time.Time{from, to})
	if len(s.ranges) == 1 {
		return provider.Metrics{"views": 150, "reach": 10}, nil
	}
	return provider.Metrics{"views": 100, "reach": 0}, nil
}

func TestMCPMetrics(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	in := &stats{}
	add := func(id, format string, days int, views float64) {
		in.posts = append(in.posts, provider.PostMetrics{ID: id, Format: format, CreatedAt: time.Now().AddDate(0, 0, -days), Metrics: provider.Metrics{"views": views}})
	}
	add("baru", "reel", 1, 9000)
	add("r1", "reel", 3, 100)
	add("r2", "reel", 4, 300)
	add("f1", "feed", 5, 10)
	add("r3", "reel", 60, 200)
	in.posts[1].Metrics["skip_rate"] = 40
	*e.reg = *provider.NewRegistry(in)
	cs := e.mcp(e.token(e.c).Token)
	other := e.mcp(e.token(e.newUser()).Token)

	type post struct {
		ID        string `json:"media_id"`
		Fresh     bool
		VsTypical map[string]float64 `json:"vs_typical"`
	}
	type typical struct {
		Posts  int
		Median map[string]float64
	}
	var out struct {
		Posts    []post
		Typical  map[string]typical
		Examined int
	}
	compare := func(kv ...any) string {
		args := map[string]any{"channel_id": ch.ID}
		for i := 0; i < len(kv); i += 2 {
			args[kv[i].(string)] = kv[i+1]
		}
		out.Posts, out.Typical = nil, nil
		e.use(cs, "compare_posts", args, "", &out)
		var ids []string
		for _, p := range out.Posts {
			ids = append(ids, p.ID)
		}
		return strings.Join(ids, ",")
	}
	if got := compare(); got != "baru,r2,r3,r1,f1" || out.Examined != 5 {
		t.Fatal(got)
	}
	// Post baru tidak ikut menentukan patokan.
	if m := out.Typical["reel"]; m.Posts != 3 || m.Median["views"] != 200 || !out.Posts[0].Fresh || out.Posts[1].Fresh || out.Posts[1].VsTypical["views"] != 1.5 {
		t.Fatalf("%+v", out)
	}
	if got := compare("format", "reel", "order", "asc", "limit", 2, "since", time.Now().AddDate(0, 0, -30).Format(time.RFC3339)); got != "r1,r2" {
		t.Fatal(got)
	}
	if got := compare("metric", "skip_rate"); got != "r1" {
		t.Fatal(got)
	}
	e.use(cs, "compare_posts", map[string]any{"channel_id": ch.ID, "metric": "viral"}, "metric harus", nil)
	e.use(other, "compare_posts", map[string]any{"channel_id": ch.ID}, "tidak ditemukan", nil)

	var one struct {
		Post    post
		Typical typical
	}
	e.use(cs, "get_post_metrics", map[string]any{"channel_id": ch.ID, "media_id": "r2"}, "", &one)
	if one.Typical.Posts != 2 || one.Typical.Median["views"] != 150 || one.Post.VsTypical["views"] != 2 {
		t.Fatalf("post ikut dibandingkan dengan dirinya sendiri: %+v", one)
	}
	e.use(cs, "get_post_metrics", map[string]any{"channel_id": ch.ID, "media_id": "x"}, "tidak ada di Instagram", nil)

	var acc struct {
		Followers int
		Change    map[string]float64 `json:"change_percent"`
	}
	e.use(cs, "get_account_metrics", map[string]any{"channel_id": ch.ID}, "", &acc)
	if _, ok := acc.Change["reach"]; ok || acc.Change["views"] != 50 || acc.Followers != 100 {
		t.Fatalf("%+v", acc)
	}
	if r := in.ranges; !r[1][1].Before(r[0][0]) || r[0][1].Sub(r[0][0]).Round(time.Hour) != r[1][1].Sub(r[1][0]).Round(time.Hour) {
		t.Fatalf("rentang pembanding salah: %v", r)
	}
	e.use(cs, "get_account_metrics", map[string]any{"channel_id": ch.ID, "from": "2020-01-01T00:00:00Z"}, "1 tahun", nil)

	in.denied = true
	e.use(cs, "compare_posts", map[string]any{"channel_id": ch.ID}, "start?metrics=1&replies=1", nil)
}

// tanpaRentang meniru platform yang hanya memberi angka saat ini.
type tanpaRentang struct{ *stats }

func (tanpaRentang) AccountMetrics(context.Context, provider.Token, time.Time, time.Time) (provider.Metrics, error) {
	return nil, provider.ErrNoPeriod
}

func TestMCPAccountWithoutPeriod(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	*e.reg = *provider.NewRegistry(tanpaRentang{&stats{}})
	var out struct {
		Followers int
		Note      string
	}
	e.use(e.mcp(e.token(e.c).Token), "get_account_metrics", map[string]any{"channel_id": ch.ID}, "", &out)
	if out.Followers == 0 || out.Note == "" {
		t.Fatalf("%+v", out)
	}
}
