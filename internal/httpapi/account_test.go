package httpapi_test

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

func (e *env) media(c *http.Client) store.Media {
	e.t.Helper()
	var u store.User
	e.call(c, "GET", "/api/me", nil, 200, &u)
	var img bytes.Buffer
	must(e.t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	m, err := e.lib.Save(e.t.Context(), "a.png", &img)
	must(e.t, err)
	m, err = e.st.CreateMedia(e.t.Context(), u.ID, m)
	must(e.t, err)
	return m
}

func TestDeleteAccount(t *testing.T) {
	e := newEnv(t)
	other := e.newUser()
	keep := e.media(other)
	keepPost := e.post(other, e.connect(other).ID, time.Now().Add(time.Hour))

	ch, m := e.connect(e.c), e.media(e.c)
	at := time.Now().Add(time.Hour)
	e.call(e.c, "POST", "/api/posts", store.PostInput{Content: "halo", ScheduledAt: at, MediaIDs: []string{m.ID},
		Targets: []store.TargetInput{{ChannelID: ch.ID}}}, 200, nil)
	var acc struct {
		Only bool `json:"only_user"`
	}
	if e.call(e.c, "GET", "/api/account", nil, 200, &acc); acc.Only {
		t.Fatal("masih ada pengguna lain")
	}
	path := "/api/account/delete"
	e.call(&http.Client{}, "POST", path, nil, 401, nil)
	e.call(e.c, "POST", path, map[string]string{"password": "salah"}, 422, nil)
	e.call(e.c, "GET", "/api/media/"+m.ID+"/file", nil, 200, nil)

	// Post yang sedang terbit menahan penghapusan.
	release := make(chan struct{})
	started := make(chan struct{})
	e.demo.step = func(*provider.Job) (provider.Result, error) {
		close(started)
		<-release
		return provider.Result{Done: true, ExternalID: "1"}, nil
	}
	p := e.post(e.c, ch.ID, time.Now())
	e.runWorker()
	<-started
	pass := map[string]string{"password": "rahasia-sekali"}
	e.call(e.c, "POST", path, pass, 409, nil)
	close(release)
	e.await(p.ID, "published")

	e.call(e.c, "POST", path, pass, 200, nil)
	e.call(e.c, "GET", "/api/me", nil, 401, nil)
	if _, err := os.Stat(e.lib.Path(m.Path)); !os.IsNotExist(err) {
		t.Fatalf("berkas media masih ada: %v", err)
	}
	if _, err := e.st.GetPublicMedia(t.Context(), m.ID); err != store.ErrNotFound {
		t.Fatalf("media masih tercatat: %v", err)
	}
	e.call(other, "GET", "/api/posts/"+keepPost.ID, nil, 200, nil)
	e.call(other, "GET", "/api/media/"+keep.ID+"/file", nil, 200, nil)
	if e.call(other, "GET", "/api/account", nil, 200, &acc); !acc.Only {
		t.Fatal("tinggal satu pengguna")
	}
}
