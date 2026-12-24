package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const youtubeFakeVideos = `{"items":[{"id":"v1","snippet":{"title":"Judul","publishedAt":"2026-12-20T10:00:00Z","thumbnails":{"medium":{"url":"https://x/a.jpg"}}},
	"statistics":{"viewCount":"200","likeCount":"8","commentCount":"2"}},{"id":"v2","snippet":{"title":"Tanpa komentar"},"statistics":{"viewCount":"5"}}]}`

func fakeUploads(w http.ResponseWriter, r *http.Request) bool {
	switch q := r.URL.Query(); r.URL.Path {
	case "/youtube/v3/channels":
		if q.Get("id") != "UCaku" {
			fmt.Fprint(w, `{"items":[]}`)
			return true
		}
		fmt.Fprint(w, `{"items":[{"contentDetails":{"relatedPlaylists":{"uploads":"UUaku"}}}]}`)
	case "/youtube/v3/playlistItems":
		fmt.Fprint(w, `{"items":[{"contentDetails":{"videoId":"v1"}},{"contentDetails":{"videoId":"v2"}}]}`)
	case "/youtube/v3/videos":
		fmt.Fprint(w, youtubeFakeVideos)
	default:
		return false
	}
	return true
}

func TestYouTubeReplies(t *testing.T) {
	reason, body := "", ""
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Error("tanpa token")
		}
		if fakeUploads(w, r) {
			return
		}
		if reason != "" {
			w.WriteHeader(403)
			fmt.Fprintf(w, `{"error":{"code":403,"message":"x","errors":[{"reason":%q}]}}`, reason)
			return
		}
		if r.Method == http.MethodPost {
			var v struct{ Snippet map[string]string }
			_ = json.NewDecoder(r.Body).Decode(&v)
			body = r.URL.String() + " " + v.Snippet["parentId"] + " " + v.Snippet["textOriginal"]
			fmt.Fprint(w, `{"id":"baru"}`)
			return
		}
		if r.URL.Query().Get("pageToken") == "" {
			fmt.Fprint(w, `{"nextPageToken":"N","items":[{"snippet":{"topLevelComment":{"id":"c2","snippet":{"textDisplay":"mau link","authorDisplayName":"@budi","authorChannelId":{"value":"UCbudi"},"publishedAt":"2026-12-24T12:00:00Z"}}},
				"replies":{"comments":[{"id":"r1","snippet":{"textOriginal":"@budi cek deskripsi","authorDisplayName":"@aku","authorChannelId":{"value":"UCaku"}}},{"id":"r2","snippet":{"textDisplay":"ikut","authorChannelId":{"value":"UClain"}}}]}}]}`)
			return
		}
		fmt.Fprint(w, `{"nextPageToken":"M","items":[{"snippet":{"topLevelComment":{"id":"c1","snippet":{"textDisplay":"lama","authorDisplayName":"@sari","publishedAt":"2026-12-20T12:00:00Z"}}}}]}`)
	})
	p := NewYouTube("i", "s", "r")
	p.API = base
	tok := Token{Access: "tok", Subject: "UCaku"}
	ms, err := p.RecentMedia(t.Context(), tok)
	if err != nil || len(ms) != 2 || ms[0].Comments != 2 || ms[1].Comments != 0 || ms[0].URL != "https://www.youtube.com/watch?v=v1" {
		t.Fatalf("%+v %v", ms, err)
	}
	cs, err := p.Comments(t.Context(), tok, "v1", time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))
	if err != nil || len(cs) != 2 || cs[0] != (Comment{"c2", "mau link", "budi", "UCbudi", time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}) {
		t.Fatalf("%+v %v", cs, err)
	}
	own, err := p.OwnReplies(t.Context(), tok, "aku", ms)
	if err != nil || !slices.Equal(own, []OwnReply{{"c2", "mau link", "{username} cek deskripsi"}}) {
		t.Fatalf("%+v %v", own, err)
	}
	if err := p.ReplyComment(t.Context(), tok, "c2", "siap"); err != nil || body != "/youtube/v3/comments?part=snippet c2 siap" {
		t.Fatal(body, err)
	}
	reason = "commentsDisabled"
	if cs, err := p.Comments(t.Context(), tok, "v1", time.Time{}); err != nil || len(cs) != 0 {
		t.Fatal(cs, err)
	}
	reason = "quotaExceeded"
	if err := p.ReplyComment(t.Context(), tok, "c2", "siap"); KindOf(err) != Transient || !Undelivered(err) {
		t.Fatal(err)
	}
}

func TestYouTubeScopes(t *testing.T) {
	base := server(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"a","refresh_token":"b","expires_in":3600,"scope":"https://www.googleapis.com/auth/youtube.upload https://www.googleapis.com/auth/youtube.force-ssl"}`)
	})
	p := NewYouTube("i", "s", "r")
	p.TokenURL = base
	tok, err := p.Exchange(t.Context(), "kode")
	if err != nil || !p.CanReply(tok.Scopes) || p.CanReply("https://www.googleapis.com/auth/youtube.upload") {
		t.Fatalf("%+v %v", tok, err)
	}
	if !strings.Contains(p.ReplyAuthURL("x"), "youtube.force-ssl") || strings.Contains(p.AuthURL("x"), "force-ssl") {
		t.Fatal("izin yang diminta salah")
	}
}
