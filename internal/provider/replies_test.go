package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestInstagramReplies(t *testing.T) {
	var sent []string
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		if r.Method == http.MethodPost {
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("tanpa token: %s", r.URL.Path)
			}
			sent = append(sent, r.URL.Path+" "+string(b))
		}
		switch {
		case r.URL.Path == "/v27.0/me/media":
			fmt.Fprint(w, `{"data":[{"id":"m1","caption":"Halo","media_type":"IMAGE","media_url":"https://x/a.jpg","comments_count":2,"timestamp":"2026-12-24T10:00:00+0000"},{"id":"m2","media_type":"VIDEO","media_url":"https://x/b.mp4"}]}`)
		case r.URL.Path == "/v27.0/m1/comments" && r.URL.Query().Get("after") == "":
			fmt.Fprint(w, `{"data":[{"id":"c2","text":"baru","username":"budi","timestamp":"2026-12-24T12:00:00+0000"}],"paging":{"cursors":{"after":"X"},"next":"https://x"}}`)
		case r.URL.Path == "/v27.0/m1/comments":
			fmt.Fprint(w, `{"data":[{"id":"c1","text":"lama","from":{"id":"9","username":"sari"},"timestamp":"2026-12-24T09:00:00+0000"}],"paging":{"cursors":{"after":"Y"},"next":"https://x"}}`)
		case r.URL.Path == "/v27.0/saring/comments" && r.URL.Query().Get("after") == "":
			fmt.Fprint(w, `{"data":[],"paging":{"cursors":{"after":"X"},"next":"https://x"}}`)
		case r.URL.Path == "/v27.0/saring/comments":
			fmt.Fprint(w, `{"data":[{"id":"c5","text":"terlihat","username":"penguji","timestamp":"2026-12-24T12:00:00+0000"}]}`)
		case r.URL.Path == "/v27.0/c9/replies":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"limit","code":4}}`)
		default:
			fmt.Fprint(w, `{"id":"ok"}`)
		}
	})
	p := NewInstagram("i", "s", "r", "v27.0")
	p.Graph = base
	tok := Token{Access: "tok"}
	ms, err := p.RecentMedia(t.Context(), tok)
	if err != nil || len(ms) != 2 || ms[0].Thumbnail == "" || ms[1].Thumbnail != "" || ms[0].Comments != 2 {
		t.Fatalf("%+v %v", ms, err)
	}
	cs, err := p.Comments(t.Context(), tok, "m1", time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC))
	if err != nil || len(cs) != 2 || cs[1].Username != "sari" || cs[0].CreatedAt.Hour() != 12 {
		t.Fatalf("%+v %v", cs, err)
	}
	if cs, err := p.Comments(t.Context(), tok, "saring", time.Time{}); err != nil || len(cs) != 1 {
		t.Fatalf("halaman kosong menghentikan pembacaan: %+v %v", cs, err)
	}
	if err := p.ReplyComment(t.Context(), tok, "c2", "cek DM"); err != nil {
		t.Fatal(err)
	}
	if err := p.DirectMessage(t.Context(), tok, "acc", "c2", "ini linknya"); err != nil {
		t.Fatal(err)
	}
	want := `/v27.0/c2/replies {"message":"cek DM"} /v27.0/acc/messages {"message":{"text":"ini linknya"},"recipient":{"comment_id":"c2"}}`
	if got := strings.Join(sent, " "); got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	err = p.ReplyComment(t.Context(), tok, "c9", "x")
	if !Undelivered(err) || KindOf(err) != Transient {
		t.Fatalf("batas panggilan harus bisa diulang: %v", err)
	}
	if !strings.Contains(p.ReplyAuthURL("s"), "manage_messages") || strings.Contains(p.AuthURL("s"), "manage_messages") {
		t.Fatal("izin pesan hanya diminta untuk balasan otomatis")
	}
	for in, want := range map[string]bool{
		`"instagram_business_basic,instagram_business_manage_comments,instagram_business_manage_messages"`: true,
		`["instagram_business_manage_messages","instagram_business_manage_comments"]`:                      true,
		`"instagram_business_basic"`: false, `null`: false,
	} {
		if got := p.CanReply(metaToken{Permissions: json.RawMessage(in)}.scopes()); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}

func TestInstagramOwnReplies(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/m1/comments" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"rusak","code":100}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[
			{"id":"c1","text":"mau link","username":"budi","replies":{"data":[
				{"text":"@budi udah aku dm yaa","username":"Aku"},{"text":"aku juga","username":"sari"},{"text":"cek ya","from":{"id":"99"}}]}},
			{"id":"c2","text":"sepi","username":"tono"}]}`))
	}))
	defer ts.Close()
	p := &Instagram{Graph: ts.URL, Version: "v1"}
	got, err := p.OwnReplies(t.Context(), Token{Access: "x", Subject: "99"}, "aku", []MediaItem{{ID: "kosong"}, {ID: "rusak", Comments: 1}, {ID: "m1", Comments: 2}})
	want := []OwnReply{{"c1", "mau link", "{username} udah aku dm yaa"}, {"c1", "mau link", "cek ya"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestInstagramOwnMessages(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("after") == "" { // halaman kosong yang masih punya lanjutan
			_, _ = w.Write([]byte(`{"data":[],"paging":{"next":"x","cursors":{"after":"2"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"messages":{"data":[{"message":"siap kak","from":{"id":"99"}},{"message":"rahasia budi","from":{"id":"5","username":"budi"}},{"message":"","from":{"id":"99"}}]}}]}`))
	}))
	defer ts.Close()
	p := &Instagram{Graph: ts.URL, Version: "v1"}
	got, err := p.OwnMessages(t.Context(), Token{Access: "x", Subject: "99"}, "aku")
	if err != nil || !slices.Equal(got, []string{"siap kak"}) {
		t.Errorf("%q %v", got, err)
	}
}
