package provider

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestThreadsReplies(t *testing.T) {
	var sent []string
	status, publish := "FINISHED", 200
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			sent = append(sent, r.URL.Path+" "+r.PostForm.Encode())
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v1.0/me/threads":
			if r.Method == http.MethodPost {
				fmt.Fprint(w, `{"id":"kontainer"}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"p1","text":"Halo","media_type":"TEXT_POST","has_replies":true,"timestamp":"2026-12-24T10:00:00+0000"},
				{"id":"p2","media_type":"IMAGE","media_url":"https://x/a.jpg","has_replies":false},{"id":"r","media_type":"REPOST_FACADE"}]}`)
		case "/v1.0/p1/replies":
			if q.Get("after") == "" {
				fmt.Fprint(w, `{"data":[{"id":"c3","text":"mau","username":"budi","timestamp":"2026-12-24T12:00:00+0000"},
					{"id":"c2","text":"punyaku","username":"aku","is_reply_owned_by_me":true,"timestamp":"2026-12-24T11:30:00+0000"},
					{"id":"cx","text":"spam","username":"spam","hide_status":"HIDDEN","timestamp":"2026-12-24T11:20:00+0000"}],"paging":{"cursors":{"after":"X"},"next":"https://x"}}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"c1","text":"lama","username":"sari","timestamp":"2026-12-24T09:00:00+0000"}],"paging":{"cursors":{"after":"Y"},"next":"https://x"}}`)
			}
		case "/v1.0/p1/conversation":
			fmt.Fprint(w, `{"data":[{"id":"o1","text":"@budi siap","username":"aku","is_reply_owned_by_me":true,"replied_to":{"id":"c3"}},
				{"id":"o2","text":"sambungan utas","username":"aku","is_reply_owned_by_me":true,"replied_to":{"id":"p1"}},{"id":"c3","text":"mau","username":"budi","replied_to":{"id":"p1"}}]}`)
		case "/v1.0/kontainer":
			fmt.Fprintf(w, `{"status":%q}`, status)
		case "/v1.0/me/threads_publish":
			w.WriteHeader(publish)
			fmt.Fprint(w, `{"id":"ok"}`)
		}
	})
	p := NewThreads("i", "s", "r")
	p.Graph = base
	tok := Token{Access: "tok", Subject: "7"}
	ms, err := p.RecentMedia(t.Context(), tok)
	if err != nil || len(ms) != 2 || ms[0].Comments != UnknownCount || ms[1].Comments != 0 || ms[1].Thumbnail == "" {
		t.Fatalf("%+v %v", ms, err)
	}
	cs, err := p.Comments(t.Context(), tok, "p1", time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	if err != nil || len(cs) != 3 || cs[0].Username != "budi" || cs[1].UserID != "7" || cs[2].ID != "c1" {
		t.Fatalf("%+v %v", cs, err)
	}
	own, err := p.OwnReplies(t.Context(), tok, "aku", ms)
	if err != nil || !slices.Equal(own, []OwnReply{{"c3", "mau", "{username} siap"}}) {
		t.Fatalf("%+v %v", own, err)
	}

	if err := p.ReplyComment(t.Context(), tok, "c3", "siap"); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !strings.Contains(sent[0], "reply_to_id=c3") || !strings.Contains(sent[1], "creation_id=kontainer") {
		t.Fatalf("%v", sent)
	}
	// Gagal sebelum langkah terbit aman diulang; gagal saat terbit tidak.
	status, sent = "ERROR", nil
	if err := p.ReplyComment(t.Context(), tok, "c3", "siap"); err == nil || !Undelivered(err) || len(sent) != 1 {
		t.Fatalf("%v %v", err, sent)
	}
	status, publish = "FINISHED", 500
	if err := p.ReplyComment(t.Context(), tok, "c3", "siap"); err == nil || Undelivered(err) {
		t.Fatalf("%v", err)
	}
}

func TestThreadsScopes(t *testing.T) {
	granted := `{"data":{"scopes":["threads_basic","threads_read_replies","threads_manage_replies"]}}`
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/access_token":
			fmt.Fprint(w, `{"access_token":"pendek","user_id":7}`)
		case "/access_token":
			fmt.Fprint(w, `{"access_token":"panjang","expires_in":5184000}`)
		case "/debug_token":
			if granted == "" {
				w.WriteHeader(500)
			}
			fmt.Fprint(w, granted)
		}
	})
	p := NewThreads("i", "s", "r")
	p.Graph = base
	tok, err := p.Exchange(t.Context(), "kode")
	if err != nil || tok.Access != "panjang" || !p.CanReply(tok.Scopes) {
		t.Fatalf("%+v %v", tok, err)
	}
	granted = ""
	if tok, err = p.Exchange(t.Context(), "kode"); err != nil || p.CanReply(tok.Scopes) {
		t.Fatalf("izin tak terbaca seharusnya hanya mengunci balasan: %+v %v", tok, err)
	}
	if u := p.ReplyAuthURL("x"); !strings.Contains(u, "threads_content_publish%2Cthreads_read_replies") {
		t.Fatal(u)
	}
}
