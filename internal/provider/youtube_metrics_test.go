package provider

import (
	"fmt"
	"maps"
	"net/http"
	"testing"
	"time"
)

func TestYouTubeMetrics(t *testing.T) {
	disabled, dates := false, []string{}
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("part") == "statistics":
			fmt.Fprint(w, `{"items":[{"statistics":{"subscriberCount":"321"}}]}`)
		case fakeUploads(w, r):
		case disabled:
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"message":"API belum aktif","errors":[{"reason":"accessNotConfigured"}]}}`)
		case q.Get("dimensions") == "video":
			if q.Get("filters") != "video==v1,v2" && q.Get("filters") != "video==v1" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"columnHeaders":[{"name":"video"},{"name":"views"},{"name":"shares"},{"name":"estimatedMinutesWatched"},{"name":"averageViewDuration"},{"name":"averageViewPercentage"},{"name":"subscribersGained"}],
				"rows":[["v1",190,10,100,30,45.678,4]]}`)
		default:
			dates = append(dates, q.Get("startDate")+".."+q.Get("endDate"))
			fmt.Fprint(w, `{"columnHeaders":[{"name":"views"},{"name":"subscribersGained"},{"name":"subscribersLost"}],"rows":[[1000,7,2]]}`)
		}
	})
	p := NewYouTube("i", "s", "r")
	p.API, p.Analytics = base, base
	tok := Token{Access: "tok", Subject: "UCaku"}
	ps, err := p.RecentMetrics(t.Context(), tok)
	want := Metrics{"views": 200, "likes": 8, "comments": 2, "shares": 10, "total_watch_seconds": 6000, "avg_watch_seconds": 30,
		"avg_view_percent": 45.68, "follows": 4, "interactions": 20, "engagement_rate": 10}
	if err != nil || len(ps) != 2 || ps[0].Format != "video" || !maps.Equal(ps[0].Metrics, want) || !maps.Equal(ps[1].Metrics, Metrics{"views": 5}) {
		t.Fatalf("%+v %v", ps, err)
	}
	// Rentang ini dan sebelumnya harus bersambung tanpa hari yang dihitung dua kali.
	from, to := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	m, err := p.AccountMetrics(t.Context(), tok, from, to)
	if err != nil || !maps.Equal(m, Metrics{"views": 1000, "new_followers": 7, "lost_followers": 2}) {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := p.AccountMetrics(t.Context(), tok, from.AddDate(0, 0, -10), from.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(dates) != 2 || dates[0] != "2026-12-10..2026-12-19" || dates[1] != "2026-11-30..2026-12-09" {
		t.Fatal(dates)
	}
	if n, err := p.Followers(t.Context(), tok); n != 321 || err != nil {
		t.Fatal(n, err)
	}
	disabled = true
	if one, err := p.PostMetrics(t.Context(), tok, "v1"); err != nil || one.Metrics["views"] != 200 || one.Metrics["shares"] != 0 {
		t.Fatalf("angka dasar seharusnya tetap ada: %+v %v", one, err)
	}
}
