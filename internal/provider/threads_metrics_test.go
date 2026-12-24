package provider

import (
	"fmt"
	"maps"
	"net/http"
	"testing"
	"time"
)

func TestThreadsMetrics(t *testing.T) {
	const post = `{"id":"p1","text":"Halo","media_type":"TEXT_POST","timestamp":"2026-12-24T10:00:00+0000","insights":{"data":[
		{"name":"views","values":[{"value":80}]},{"name":"likes","values":[{"value":3}]},{"name":"replies","values":[{"value":1}]},{"name":"shares","values":[{"value":0}]}]}}`
	since := ""
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/v1.0/me/threads":
			fmt.Fprint(w, `{"data":[`+post+`,{"id":"r","media_type":"REPOST_FACADE"}]}`)
		case r.URL.Path == "/v1.0/p1":
			fmt.Fprint(w, post)
		case q.Get("metric") == "followers_count":
			fmt.Fprint(w, `{"data":[{"name":"followers_count","total_value":{"value":193}}]}`)
		default:
			since = q.Get("since")
			fmt.Fprint(w, `{"data":[{"name":"views","values":[{"value":14},{"value":163}]},{"name":"likes","total_value":{"value":3}}]}`)
		}
	})
	p := NewThreads("i", "s", "r")
	p.Graph = base
	tok := Token{Access: "tok"}
	want := Metrics{"views": 80, "likes": 3, "comments": 1, "shares": 0, "interactions": 4, "engagement_rate": 5}
	ps, err := p.RecentMetrics(t.Context(), tok)
	if err != nil || len(ps) != 1 || ps[0].Format != "thread" || !maps.Equal(ps[0].Metrics, want) {
		t.Fatalf("%+v %v", ps, err)
	}
	if one, err := p.PostMetrics(t.Context(), tok, "p1"); err != nil || !maps.Equal(one.Metrics, want) {
		t.Fatalf("%+v %v", one, err)
	}
	m, err := p.AccountMetrics(t.Context(), tok, time.Unix(0, 0), time.Unix(1800000000, 0))
	if err != nil || since != "1712991600" || !maps.Equal(m, Metrics{"profile_views": 177, "likes": 3}) {
		t.Fatalf("%+v %v %s", m, err, since)
	}
	if n, err := p.Followers(t.Context(), tok); n != 193 || err != nil {
		t.Fatal(n, err)
	}
	if p.CanMeasure("threads_basic") || !p.CanMeasure("threads_basic,threads_manage_insights") {
		t.Fatal("pemeriksaan izin salah")
	}
}
