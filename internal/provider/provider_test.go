package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func tempMedia(t *testing.T, size int, mime string) Media {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return Media{ID: "m", Path: p, URL: "https://x.test/m.jpg", MIME: mime, Size: int64(size)}
}

func newJob(post Post) *Job {
	return &Job{Token: Token{Access: "tok"}, AccountID: "acc", Post: post, State: map[string]string{},
		SaveFunc: func(context.Context, map[string]string) error { return nil }}
}

// drive menjalankan Step sampai selesai, sambil meniru simpan-muat state dari database.
func drive(t *testing.T, p Provider, j *Job) (Result, error) {
	t.Helper()
	for range 20 {
		j.State = maps.Clone(j.State)
		r, err := p.Step(t.Context(), j)
		if err != nil || r.Done {
			return r, err
		}
	}
	t.Fatal("tidak pernah selesai")
	return Result{}, nil
}

func server(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func TestInstagramCarousel(t *testing.T) {
	created, published := 0, 0
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case r.URL.Path == "/v27.0/acc/media":
			created++
			if created <= 2 && (r.Form.Get("is_carousel_item") != "true" || r.Form.Get("caption") != "") {
				t.Errorf("anak carousel salah: %v", r.Form)
			}
			if created == 3 && (r.Form.Get("children") != "c1,c2" || r.Form.Get("caption") != "halo") {
				t.Errorf("induk carousel salah: %v", r.Form)
			}
			fmt.Fprintf(w, `{"id":"c%d"}`, created)
		case r.URL.Path == "/v27.0/acc/media_publish":
			published++
			fmt.Fprint(w, `{"id":"post"}`)
		case r.URL.Query().Get("fields") == "permalink":
			fmt.Fprint(w, `{"permalink":"https://ig/p"}`)
		default:
			fmt.Fprint(w, `{"status_code":"FINISHED"}`)
		}
	})
	p := NewInstagram("i", "s", "r", "v27.0")
	p.Graph = base
	m := tempMedia(t, 10, "image/jpeg")
	r, err := drive(t, p, newJob(Post{Content: "halo", Media: []Media{m, m}}))
	if err != nil || r.URL != "https://ig/p" || created != 3 || published != 1 {
		t.Fatalf("r=%+v err=%v created=%d published=%d", r, err, created, published)
	}
}

// Publish sukses di sisi Meta tetapi responsnya hilang: tidak boleh terbit dua kali.
func TestThreadsLostPublishResponseIsNotRepeated(t *testing.T) {
	published := 0
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/threads"):
			fmt.Fprint(w, `{"id":"c"}`)
		case strings.HasSuffix(r.URL.Path, "/threads_publish"):
			published++
			panic(http.ErrAbortHandler)
		case published > 0:
			fmt.Fprint(w, `{"status":"PUBLISHED"}`)
		default:
			fmt.Fprint(w, `{"status":"FINISHED"}`)
		}
	})
	p := NewThreads("i", "s", "r")
	p.Graph = base
	j := newJob(Post{Content: "halo"})
	_, err := drive(t, p, j)
	if KindOf(err) != Transient || !j.Committing() {
		t.Fatalf("err=%v state=%v", err, j.State)
	}
	if strings.Contains(err.Error(), "tok") {
		t.Fatalf("token bocor di pesan error: %v", err)
	}
	r, err := drive(t, p, j)
	if err != nil || !r.Done || published != 1 {
		t.Fatalf("r=%+v err=%v published=%d", r, err, published)
	}
}

func TestLinkedInCommitOutcomes(t *testing.T) {
	var mode atomic.Value
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Linkedin-Version") != "202611" {
			t.Error("header versi hilang")
		}
		switch mode.Load() {
		case "ok":
			w.Header().Set("x-restli-id", "urn:li:share:1")
			w.WriteHeader(http.StatusCreated)
		case "abort":
			panic(http.ErrAbortHandler)
		case "reject":
			w.WriteHeader(http.StatusUnprocessableEntity)
			fmt.Fprint(w, `{"message":"duplikat"}`)
		}
	})
	p := NewLinkedIn("i", "s", "r", "202611", false)
	p.API = base
	for _, tc := range []struct {
		mode       string
		kind       Kind
		committing bool
	}{{"abort", Uncertain, true}, {"reject", Permanent, false}} {
		mode.Store(tc.mode)
		j := newJob(Post{Content: "x"})
		_, err := p.Step(t.Context(), j)
		if KindOf(err) != tc.kind || j.Committing() != tc.committing {
			t.Errorf("%s: err=%v state=%v", tc.mode, err, j.State)
		}
	}
	mode.Store("ok")
	r, err := drive(t, p, newJob(Post{Content: "x"}))
	if err != nil || r.URL != "https://www.linkedin.com/feed/update/urn:li:share:1" {
		t.Fatalf("%+v %v", r, err)
	}
	// Crash setelah niat tercatat: harus tidak pasti, bukan mengirim ulang.
	j := newJob(Post{Content: "x"})
	j.State[stateCommitting] = "1"
	if _, err := p.Step(t.Context(), j); KindOf(err) != Uncertain {
		t.Fatalf("err=%v", err)
	}
}

func TestLinkedInVideoParts(t *testing.T) {
	var base string
	var sizes []int
	base = server(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/up/"):
			b, _ := io.ReadAll(r.Body)
			sizes = append(sizes, len(b))
			w.Header().Set("ETag", "e"+r.URL.Path[4:])
		case r.URL.Query().Get("action") == "initializeUpload":
			fmt.Fprintf(w, `{"value":{"video":"urn:li:video:9","uploadToken":"","uploadInstructions":[
				{"firstByte":0,"lastByte":5,"uploadUrl":"%[1]s/up/1"},{"firstByte":6,"lastByte":9,"uploadUrl":"%[1]s/up/2"}]}}`, base)
		case r.URL.Query().Get("action") == "finalizeUpload":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"uploadedPartIds":["e1","e2"]`) {
				t.Errorf("finalize: %s", b)
			}
		case strings.HasPrefix(r.URL.Path, "/rest/videos/"):
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/rest/posts":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"id":"urn:li:video:9"`) {
				t.Errorf("post: %s", b)
			}
			w.WriteHeader(http.StatusCreated)
		}
	})
	p := NewLinkedIn("i", "s", "r", "202611", false)
	p.API = base
	r, err := drive(t, p, newJob(Post{Content: "x", Media: []Media{tempMedia(t, 10, "video/mp4")}}))
	if err != nil || !r.Done || fmt.Sprint(sizes) != "[6 4]" {
		t.Fatalf("%+v %v %v", r, err, sizes)
	}
}

func TestEscapeLittle(t *testing.T) {
	if got, want := escapeLittle("Halo (dunia) #golang # a_b"), `Halo \(dunia\) #golang \# a\_b`; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestYouTubeResumesAfterFailure(t *testing.T) {
	const size = 700 << 10
	received, starts, failOnce := int64(0), 0, true
	var base string
	base = server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			starts++
			w.Header().Set("Location", base+"/session")
			return
		}
		b, _ := io.ReadAll(r.Body)
		if len(b) > 0 {
			var from int64
			fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-", &from)
			if from != received {
				t.Errorf("offset %d, seharusnya %d", from, received)
			}
			if received > 0 && failOnce {
				failOnce = false
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			received += int64(len(b))
		}
		if received == size {
			fmt.Fprint(w, `{"id":"vid"}`)
			return
		}
		if received > 0 {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", received-1))
		}
		w.WriteHeader(http.StatusPermanentRedirect)
	})
	p := NewYouTube("i", "s", "r")
	p.API, p.ChunkSize = base, 256<<10
	j := newJob(Post{Media: []Media{tempMedia(t, size, "video/mp4")}, Settings: json.RawMessage(`{"title":"a","privacy":"private","made_for_kids":false}`)})
	if _, err := drive(t, p, j); KindOf(err) != Transient {
		t.Fatalf("err=%v", err)
	}
	r, err := drive(t, p, j)
	if err != nil || r.ExternalID != "vid" || starts != 1 {
		t.Fatalf("%+v %v starts=%d", r, err, starts)
	}
}

func TestTikTokChunks(t *testing.T) {
	for _, size := range []int64{1, 5_000_000, 64_000_000, 64_000_001, 95_999_999, 1_000_000_000} {
		chunk, count := tiktokChunks(size)
		last := size - chunk*(count-1)
		if count != size/chunk || last > 128_000_000 || (count > 1 && (chunk < 5<<20 || last < chunk)) || chunk > 64_000_000 {
			t.Errorf("size=%d chunk=%d count=%d last=%d", size, chunk, count, last)
		}
	}
}

func TestTikTokVideo(t *testing.T) {
	var base string
	polls := 0
	base = server(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "creator_info"):
			fmt.Fprint(w, `{"data":{"privacy_level_options":["SELF_ONLY"],"duet_disabled":true},"error":{"code":"ok"}}`)
		case strings.Contains(r.URL.Path, "video/init"):
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"disable_duet":true`) || !strings.Contains(string(b), `"total_chunk_count":1`) {
				t.Errorf("init: %s", b)
			}
			fmt.Fprintf(w, `{"data":{"publish_id":"p","upload_url":"%s/up"},"error":{"code":"ok"}}`, base)
		case r.URL.Path == "/up":
			if r.Header.Get("Content-Range") != "bytes 0-99/100" {
				t.Errorf("range: %s", r.Header.Get("Content-Range"))
			}
			w.WriteHeader(http.StatusCreated)
		default:
			if polls++; polls == 1 {
				fmt.Fprint(w, `{"data":{"status":"PROCESSING_UPLOAD","uploaded_bytes":100},"error":{"code":"ok"}}`)
				return
			}
			fmt.Fprint(w, `{"data":{"status":"PUBLISH_COMPLETE","publicaly_available_post_id":[7300000000000000001]},"error":{"code":"ok"}}`)
		}
	})
	p := NewTikTok("k", "s", "r")
	p.API = base
	post := Post{Media: []Media{tempMedia(t, 100, "video/mp4")}, Settings: json.RawMessage(`{"privacy":"SELF_ONLY","allow_duet":true,"consent":true}`)}
	r, err := drive(t, p, newJob(post))
	if err != nil || r.ExternalID != "7300000000000000001" {
		t.Fatalf("%+v %v", r, err)
	}
	post.Settings = json.RawMessage(`{"privacy":"PUBLIC_TO_EVERYONE"}`)
	if _, err := drive(t, p, newJob(post)); KindOf(err) != Permanent {
		t.Fatalf("err=%v", err)
	}
}

func TestInstagramExchangeKeepsLargeUserID(t *testing.T) {
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			fmt.Fprint(w, `{"data":[{"access_token":"short","user_id":17841400000000001}]}`)
			return
		}
		fmt.Fprint(w, `{"access_token":"long","expires_in":5183944}`)
	})
	p := NewInstagram("i", "s", "r", "v27.0")
	p.APIBase, p.Graph = base, base
	tok, err := p.Exchange(t.Context(), "code#_")
	if err != nil || tok.Access != "long" || tok.Subject != "17841400000000001" || time.Until(tok.ExpiresAt) < 50*24*time.Hour {
		t.Fatalf("%+v %v", tok, err)
	}
}

func TestValidate(t *testing.T) {
	img := Media{MIME: "image/jpeg", Size: 1000, Width: 1080, Height: 1080}
	vid := Media{MIME: "video/mp4", Size: 1 << 20, Duration: 10 * time.Second}
	for _, tc := range []struct {
		name string
		p    Provider
		post Post
		ok   bool
	}{
		{"ig tanpa media", &Instagram{}, Post{Content: "x"}, false},
		{"ig foto", &Instagram{}, Post{Media: []Media{img}}, true},
		{"ig story ganda", &Instagram{}, Post{Media: []Media{img, img}, Settings: json.RawMessage(`{"type":"story"}`)}, false},
		{"threads teks", &Threads{}, Post{Content: "x"}, true},
		{"threads kepanjangan", &Threads{}, Post{Content: strings.Repeat("a", 501)}, false},
		{"yt lengkap", &YouTube{}, Post{Media: []Media{vid}, Settings: json.RawMessage(`{"title":"a","privacy":"public","made_for_kids":false}`)}, true},
		{"yt tanpa deklarasi anak", &YouTube{}, Post{Media: []Media{vid}, Settings: json.RawMessage(`{"title":"a","privacy":"public"}`)}, false},
		{"tiktok tanpa persetujuan", &TikTok{}, Post{Media: []Media{vid}, Settings: json.RawMessage(`{"privacy":"SELF_ONLY"}`)}, false},
		{"tiktok campur", &TikTok{}, Post{Media: []Media{vid, img}, Settings: json.RawMessage(`{"privacy":"SELF_ONLY","consent":true}`)}, false},
		{"linkedin teks", &LinkedIn{}, Post{Content: "x"}, true},
		{"pengaturan rusak", &LinkedIn{}, Post{Content: "x", Settings: json.RawMessage(`[]`)}, false},
	} {
		if errs := tc.p.Validate(tc.post); (len(errs) == 0) != tc.ok {
			t.Errorf("%s: %v", tc.name, errs)
		}
	}
}
