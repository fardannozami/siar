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

const linkedinFakePosts = `{"elements":[{"id":"urn:li:share:1","commentary":"Halo \\(semua\\) {hashtag|\\#|kerja} @[Budi](urn:li:person:x)","publishedAt":1798000000000},{"id":"urn:li:ugcPost:2","publishedAt":1797000000000}]}`

func TestLinkedInReplies(t *testing.T) {
	const root = "urn:li:comment:(urn:li:activity:9,5)"
	var sent map[string]any
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Linkedin-Version") != "202611" {
			t.Error("versi hilang")
		}
		switch path := r.URL.Path; {
		case path == "/rest/posts":
			if r.URL.Query().Get("author") != "urn:li:organization:7" || r.Header.Get("X-RestLi-Method") != "FINDER" {
				t.Error(r.URL, r.Header)
			}
			fmt.Fprint(w, linkedinFakePosts)
		case r.Method == http.MethodPost && path == "/rest/socialActions/"+root+"/comments":
			_ = json.NewDecoder(r.Body).Decode(&sent)
			w.WriteHeader(201)
			fmt.Fprint(w, `{}`)
		case path == "/rest/socialActions/urn:li:share:1/comments":
			fmt.Fprintf(w, `{"elements":[{"commentUrn":"lama","actor":"urn:li:person:a","message":{"text":"x"},"created":{"time":1000}},
				{"commentUrn":%q,"actor":"urn:li:person:b","message":{"text":"mau"},"created":{"time":1798000500000}},
				{"commentUrn":"sendiri","actor":"urn:li:organization:7","message":{"text":"info"},"created":{"time":1798000900000}}]}`, root)
		case path == "/rest/socialActions/"+root+"/comments":
			fmt.Fprint(w, `{"elements":[{"actor":"urn:li:organization:7","message":{"text":"siap"}},{"actor":"urn:li:person:b","message":{"text":"ok"}}]}`)
		default:
			fmt.Fprint(w, `{"elements":[]}`)
		}
	})
	p := NewLinkedIn("i", "s", "r", "202611", true)
	p.API = base
	tok := Token{Access: "tok", Subject: "urn:li:organization:7"}
	ms, err := p.RecentMedia(t.Context(), tok)
	if err != nil || len(ms) != 2 || ms[0].Caption != "Halo (semua) #kerja Budi" || ms[0].Comments != UnknownCount {
		t.Fatalf("%+v %v", ms, err)
	}
	cs, err := p.Comments(t.Context(), tok, "urn:li:share:1", time.UnixMilli(1798000000000))
	if err != nil || len(cs) != 2 || cs[0].ID != "sendiri" || cs[1].ID != root || cs[1].UserID != "urn:li:person:b" {
		t.Fatalf("%+v %v", cs, err)
	}
	own, err := p.OwnReplies(t.Context(), tok, "", ms)
	if err != nil || !slices.Equal(own, []OwnReply{{root, "mau", "siap"}}) {
		t.Fatalf("%+v %v", own, err)
	}
	if err := p.ReplyComment(t.Context(), tok, root, "halo"); err != nil || sent["object"] != "urn:li:activity:9" || sent["actor"] != "urn:li:organization:7" || sent["parentComment"] != root {
		t.Fatal(sent, err)
	}
	if err := p.ReplyComment(t.Context(), tok, "ngawur", "halo"); !Undelivered(err) {
		t.Fatal(err)
	}
}

func TestLinkedInSupports(t *testing.T) {
	for _, c := range []struct {
		pages   bool
		account string
		want    bool
	}{{true, "urn:li:organization:7", true}, {true, "urn:li:person:7", false}, {false, "urn:li:organization:7", false}} {
		p := NewLinkedIn("i", "s", "r", "v", c.pages)
		if _, ok := Supported[Replier](p, c.account); ok != c.want {
			t.Errorf("%+v", c)
		}
		if strings.Contains(p.ReplyAuthURL("x"), "social_feed") != c.pages {
			t.Errorf("izin halaman hanya boleh diminta bila fiturnya aktif: %+v", c)
		}
	}
}
