package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fardannozami/siar/internal/config"
	"github.com/fardannozami/siar/internal/httpapi"
	"github.com/fardannozami/siar/internal/media"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
	"github.com/fardannozami/siar/internal/worker"
)

// scripted adalah Demo dengan perilaku publikasi yang bisa diatur tes.
type scripted struct {
	provider.Demo
	step func(*provider.Job) (provider.Result, error)
}

func (s *scripted) Step(ctx context.Context, j *provider.Job) (provider.Result, error) {
	if s.step != nil {
		return s.step(j)
	}
	return s.Demo.Step(ctx, j)
}

type env struct {
	srv    *httpapi.Server
	t      *testing.T
	base   string
	c      *http.Client
	st     *store.Store
	lib    *media.Library
	reg    *provider.Registry
	demo   *scripted
	schema string
}

func newEnv(t *testing.T) *env {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL kosong")
	}
	t.Parallel()
	// Schema sendiri per tes, supaya worker tidak saling mengambil pekerjaan.
	schema := fmt.Sprintf("t%d_%s", time.Now().UnixNano(), strings.ToLower(t.Name()))
	db, err := pgx.Connect(t.Context(), dsn)
	must(t, err)
	_, err = db.Exec(t.Context(), "CREATE SCHEMA "+schema)
	must(t, err)
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = db.Close(context.Background())
	})
	dsn += "&search_path=" + schema
	box, err := secret.New(strings.Repeat("k", 32))
	must(t, err)
	st, err := store.Open(t.Context(), dsn, box)
	must(t, err)
	t.Cleanup(st.Close)
	e := &env{t: t, st: st, demo: &scripted{}, schema: schema}
	e.reg = provider.NewRegistry(e.demo)
	ts := httptest.NewUnstartedServer(nil)
	e.base = "http://" + ts.Listener.Addr().String()
	e.demo.Redirect = e.base + "/api/oauth/demo/callback"
	e.lib, err = media.New(t.TempDir(), e.base, box)
	must(t, err)
	srv := &httpapi.Server{Config: config.Config{PublicURL: e.base, AllowRegistration: true, MaxUploadBytes: 1 << 20,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}},
		Store: st, Library: e.lib, Providers: e.reg, Web: fstest.MapFS{"index.html": {Data: []byte("<app>")}}}
	e.srv = srv
	ts.Config.Handler = srv.Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	e.c = e.newUser()
	return e
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) newUser() *http.Client {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	e.call(c, "POST", "/api/auth/register", map[string]string{
		"email": fmt.Sprintf("u%d@test.dev", time.Now().UnixNano()), "name": "Uji", "password": "rahasia-sekali"}, 200, nil)
	return c
}

func (e *env) call(c *http.Client, method, path string, in any, want int, out any) {
	e.t.Helper()
	b, _ := json.Marshal(in)
	req, _ := http.NewRequest(method, e.base+path, bytes.NewReader(b))
	res, err := c.Do(req)
	must(e.t, err)
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		e.t.Fatalf("%s %s: %d (ingin %d): %s", method, path, res.StatusCode, want, body)
	}
	if out != nil {
		must(e.t, json.Unmarshal(body, out))
	}
}

func (e *env) connect(c *http.Client) store.Channel {
	e.t.Helper()
	e.call(c, "GET", "/api/oauth/demo/start", nil, 200, nil)
	var cs []store.Channel
	e.call(c, "GET", "/api/channels", nil, 200, &cs)
	if len(cs) != 1 {
		e.t.Fatalf("kanal: %+v", cs)
	}
	return cs[0]
}

func (e *env) post(c *http.Client, ch string, at time.Time) store.Post {
	e.t.Helper()
	var p store.Post
	e.call(c, "POST", "/api/posts", store.PostInput{Content: "halo", ScheduledAt: at, Targets: []store.TargetInput{{ChannelID: ch}}}, 200, &p)
	return p
}

func (e *env) runWorker() {
	ctx, cancel := context.WithCancel(e.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&worker.Worker{Store: e.st, Library: e.lib, Providers: e.reg, Slots: 3, Interval: 50 * time.Millisecond}).Run(ctx)
	}()
	e.t.Cleanup(func() { cancel(); <-done })
}

func (e *env) await(id, status string) store.Target {
	e.t.Helper()
	var p store.Post
	for range 100 {
		e.call(e.c, "GET", "/api/posts/"+id, nil, 200, &p)
		if p.Targets[0].Status == status {
			return p.Targets[0]
		}
		time.Sleep(100 * time.Millisecond)
	}
	e.t.Fatalf("status %s, ingin %s: %+v", p.Targets[0].Status, status, p.Targets[0])
	return store.Target{}
}

func TestScheduleAndPublish(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	later := e.post(e.c, ch.ID, time.Now().Add(time.Hour))
	now := e.post(e.c, ch.ID, time.Now().Add(-time.Minute))
	e.runWorker()
	e.await(now.ID, "published")
	e.await(later.ID, "scheduled")

	e.call(e.c, "PUT", "/api/posts/"+now.ID, store.PostInput{ScheduledAt: time.Now(), Draft: true}, 409, nil)
	e.call(e.c, "POST", "/api/posts/"+later.ID+"/reschedule", map[string]any{"scheduled_at": time.Now().Add(2 * time.Hour)}, 200, nil)
	e.call(e.c, "DELETE", "/api/posts/"+later.ID, nil, 200, nil)
}

func TestOutcomes(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	var kind provider.Kind
	e.demo.step = func(*provider.Job) (provider.Result, error) {
		return provider.Result{}, &provider.Error{Kind: kind, Msg: "gagal"}
	}
	kind = provider.Uncertain
	p := e.post(e.c, ch.ID, time.Now())
	e.runWorker()
	tg := e.await(p.ID, "uncertain")
	e.call(e.c, "POST", "/api/targets/"+tg.ID+"/retry", map[string]bool{}, 409, nil) // butuh force
	e.call(e.c, "POST", "/api/targets/"+tg.ID+"/confirm", nil, 200, nil)
	e.await(p.ID, "published")
}

func TestAuthFailureMarksChannel(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	e.demo.step = func(*provider.Job) (provider.Result, error) {
		return provider.Result{}, &provider.Error{Kind: provider.Auth, Msg: "dicabut"}
	}
	p := e.post(e.c, ch.ID, time.Now())
	e.runWorker()
	e.await(p.ID, "failed")
	var cs []store.Channel
	e.call(e.c, "GET", "/api/channels", nil, 200, &cs)
	if cs[0].Status != "needs_reconnect" {
		t.Fatalf("%+v", cs)
	}
	if again := e.connect(e.c); again.ID != ch.ID || again.Status != "active" {
		t.Fatalf("hubung ulang: %+v", again)
	}
}

func TestClaimIsExclusiveAndFenced(t *testing.T) {
	e := newEnv(t)
	p := e.post(e.c, e.connect(e.c).ID, time.Now())
	mine := func(cs []store.Claim, err error) *store.Claim {
		must(t, err)
		for _, c := range cs {
			if c.PostID == p.ID {
				return &c
			}
		}
		return nil
	}
	first := mine(e.st.Claim(t.Context(), 100, 300*time.Millisecond))
	if first == nil || mine(e.st.Claim(t.Context(), 100, time.Minute)) != nil {
		t.Fatal("klaim tidak eksklusif")
	}
	time.Sleep(400 * time.Millisecond) // worker pertama dianggap mati
	second := mine(e.st.Claim(t.Context(), 100, time.Minute))
	if second == nil {
		t.Fatal("pekerjaan terlantar tidak diambil alih")
	}
	if err := e.st.SaveState(t.Context(), *first, map[string]string{"a": "b"}); err != store.ErrLostLock {
		t.Fatalf("worker lama masih bisa menulis: %v", err)
	}
	must(t, e.st.Finish(t.Context(), *second, map[string]string{}, store.Outcome{Status: "failed"}))
}

func TestIsolationBetweenUsers(t *testing.T) {
	e := newEnv(t)
	ch := e.connect(e.c)
	p := e.post(e.c, ch.ID, time.Now().Add(time.Hour))
	other := e.newUser()
	e.call(other, "GET", "/api/posts/"+p.ID, nil, 404, nil)
	e.call(other, "DELETE", "/api/posts/"+p.ID, nil, 404, nil)
	e.call(other, "DELETE", "/api/channels/"+ch.ID, nil, 404, nil)
	e.call(other, "POST", "/api/posts", store.PostInput{Content: "x", ScheduledAt: time.Now(), Targets: []store.TargetInput{{ChannelID: ch.ID}}}, 404, nil)
	e.call(http.DefaultClient, "GET", "/api/posts", nil, 401, nil)
	e.call(e.c, "GET", "/api/posts/bukan-uuid", nil, 404, nil)
}

func TestMediaUploadAndSignedURL(t *testing.T) {
	e := newEnv(t)
	upload := func(data []byte, want int) (m store.Media) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "a.png")
		_, _ = fw.Write(data)
		mw.Close()
		res, err := e.c.Post(e.base+"/api/media", mw.FormDataContentType(), &buf)
		must(t, err)
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("status %d, ingin %d", res.StatusCode, want)
		}
		_ = json.NewDecoder(res.Body).Decode(&m)
		return m
	}
	upload([]byte("<script>alert(1)</script>"), 415)
	upload(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 2<<20)...), 413)
	var img bytes.Buffer
	must(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 20, 10))))
	m := upload(img.Bytes(), 201)
	if m.MIME != "image/jpeg" || m.Width != 20 {
		t.Fatalf("%+v", m)
	}
	full, err := e.st.GetPublicMedia(t.Context(), m.ID)
	must(t, err)
	url := e.lib.PublicURL(full)
	for u, want := range map[string]int{url: 200, strings.Replace(url, "/m/", "/m/9", 1): 404} {
		res, err := http.Get(u)
		must(t, err)
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d", u, res.StatusCode)
		}
	}
	var p store.Post
	e.call(e.c, "POST", "/api/posts", store.PostInput{Content: "x", Draft: true, ScheduledAt: time.Now(), MediaIDs: []string{m.ID}}, 200, &p)
	e.call(e.c, "DELETE", "/api/media/"+m.ID, nil, 409, nil)
	e.call(e.c, "DELETE", "/api/posts/"+p.ID, nil, 200, nil)
	e.call(e.c, "DELETE", "/api/media/"+m.ID, nil, 200, nil)
}
