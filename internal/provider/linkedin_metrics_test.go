package provider

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLinkedInMetrics(t *testing.T) {
	const total = `"totalShareStatistics":{"impressionCount":200,"uniqueImpressionsCount":100,"clickCount":5,"likeCount":3,"commentCount":1,"shareCount":1}`
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch path := r.URL.Path; {
		case path == "/rest/posts":
			fmt.Fprint(w, linkedinFakePosts)
		case path == "/rest/posts/urn:li:ugcPost:2":
			fmt.Fprint(w, `{"id":"urn:li:ugcPost:2"}`)
		case strings.HasPrefix(path, "/rest/networkSizes/urn:li:organization:7"):
			fmt.Fprint(w, `{"firstDegreeSize":88}`)
		case q.Get("organizationalEntity") != "urn:li:organization:7":
			t.Error(r.URL)
		case q.Get("timeIntervals") != "":
			if q.Get("timeIntervals") != "(timeRange:(start:1796860800000,end:1797033600000),timeGranularityType:DAY)" {
				t.Error(q.Get("timeIntervals"))
			}
			fmt.Fprintf(w, `{"elements":[{%s},{%s}]}`, total, total)
		case q.Get("shares") == "List(urn:li:share:1)":
			fmt.Fprintf(w, `{"elements":[{"share":"urn:li:share:1",%s}]}`, total)
		case q.Get("ugcPosts") == "List(urn:li:ugcPost:2)":
			fmt.Fprint(w, `{"elements":[]}`)
		default:
			t.Error(r.URL)
		}
	})
	p := NewLinkedIn("i", "s", "r", "202611", true)
	p.API = base
	tok := Token{Access: "tok", Subject: "urn:li:organization:7"}
	ps, err := p.RecentMetrics(t.Context(), tok)
	want := Metrics{"views": 200, "reach": 100, "clicks": 5, "likes": 3, "comments": 1, "shares": 1, "interactions": 10, "engagement_rate": 10}
	if err != nil || len(ps) != 2 || !maps.Equal(ps[0].Metrics, want) || ps[1].Metrics["views"] != 0 || ps[0].Format != "post" {
		t.Fatalf("%+v %v", ps, err)
	}
	if one, err := p.PostMetrics(t.Context(), tok, "urn:li:ugcPost:2"); err != nil || one.ID != "urn:li:ugcPost:2" {
		t.Fatalf("%+v %v", one, err)
	}
	from := time.UnixMilli(1796860800000).Add(5 * time.Hour)
	m, err := p.AccountMetrics(t.Context(), tok, from, from.Add(48*time.Hour))
	if _, reach := m["reach"]; err != nil || reach || m["views"] != 400 || m["engagement_rate"] != 5 {
		t.Fatalf("%+v %v", m, err)
	}
	if n, err := p.Followers(t.Context(), tok); n != 88 || err != nil {
		t.Fatal(n, err)
	}
	if p.CanMeasure("r_organization_social") || !strings.Contains(p.MetricsAuthURL("x", true), "social_feed") {
		t.Fatal("izin salah")
	}
}
