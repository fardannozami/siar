package httpapi_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fardannozami/siar/internal/store"
)

func TestOldVideosBecomePreviews(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg tidak ada")
	}
	e := newEnv(t)
	ch := e.connect(e.c)
	db, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL")+"&search_path="+e.schema)
	must(t, err)
	defer db.Close(t.Context())
	var me store.User
	e.call(e.c, "GET", "/api/me", nil, 200, &me)
	src := filepath.Join(t.TempDir(), "a.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=d=3:s=64x48:r=10", "-pix_fmt", "yuv420p", src).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}

	upload := func() store.Media {
		f, err := os.Open(src)
		must(t, err)
		defer f.Close()
		m, err := e.lib.Save(t.Context(), "a.mp4", f)
		must(t, err)
		m, err = e.st.CreateMedia(t.Context(), me.ID, m)
		must(t, err)
		return m
	}
	draft := func(m store.Media) store.Post {
		var p store.Post
		e.call(e.c, "POST", "/api/posts", store.PostInput{Content: "x", Draft: true, ScheduledAt: time.Now(), MediaIDs: []string{m.ID},
			Targets: []store.TargetInput{{ChannelID: ch.ID}}}, 200, &p)
		return p
	}
	set := func(p store.Post, status string, days int) {
		_, err := db.Exec(t.Context(), `UPDATE post_targets SET status = $2, published_at = now() - make_interval(days => $3) WHERE post_id = $1`, p.ID, status, days)
		must(t, err)
	}

	keep := map[string]store.Media{}
	for name, f := range map[string]func(store.Media){
		"baru terbit":        func(m store.Media) { set(draft(m), "published", 6) },
		"gagal":              func(m store.Media) { set(draft(m), "failed", 30) },
		"perlu dicek":        func(m store.Media) { set(draft(m), "uncertain", 30) },
		"dipakai draf lain":  func(m store.Media) { set(draft(m), "published", 30); draft(m) },
		"belum dipakai post": func(store.Media) {},
	} {
		m := upload()
		f(m)
		keep[name] = m
	}
	old := upload() // diunggah terakhir, jadi diproses paling akhir
	post := draft(old)
	set(post, "published", 8)

	// Video yang dipakai lagi setelah dipilih worker tidak boleh diganti.
	for name, m := range keep {
		if done, err := e.st.ArchiveVideo(t.Context(), m.ID, 7*24*time.Hour, store.Media{Path: "x.jpg", MIME: "image/jpeg"}); done || err != nil {
			t.Fatal(name, done, err)
		}
	}

	e.runWorker()
	var got store.Media
	for range 100 {
		var p store.Post
		e.call(e.c, "GET", "/api/posts/"+post.ID, nil, 200, &p)
		if got = p.Media[0]; got.Archived {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !got.Archived || got.MIME != "image/jpeg" || got.Size == 0 {
		t.Fatalf("video lama belum diganti: %+v", got)
	}
	res, err := e.c.Get(e.base + "/api/media/" + old.ID + "/file")
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal("pratinjau tidak tersaji", res.Status, res.Header)
	}
	gone := false
	for range 50 { // berkas dihapus sesaat setelah database diperbarui
		if _, err := os.Stat(e.lib.Path(old.Path)); os.IsNotExist(err) {
			gone = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !gone {
		t.Fatal("berkas video masih ada")
	}
	for name, m := range keep {
		if _, err := os.Stat(e.lib.Path(m.Path)); err != nil {
			t.Errorf("%s: video ikut terhapus: %v", name, err)
		}
	}

	// Pratinjau tidak boleh terkirim sebagai foto di post baru.
	in := store.PostInput{Content: "x", ScheduledAt: time.Now().Add(time.Hour), MediaIDs: []string{old.ID}, Targets: []store.TargetInput{{ChannelID: ch.ID}}}
	e.call(e.c, "POST", "/api/posts", in, 422, nil)
	in.Draft = true
	e.call(e.c, "POST", "/api/posts", in, 404, nil)
	var list []store.Media
	e.call(e.c, "GET", "/api/media", nil, 200, &list)
	if len(list) != len(keep) {
		t.Fatalf("daftar media: %d", len(list))
	}
}
