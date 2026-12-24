package provider

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInstagramMetrics(t *testing.T) {
	var limits []string
	small := false
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v27.0/me/media":
			limits = append(limits, q.Get("limit"))
			if q.Get("limit") != "10" { // post sebelum akun bisnis ikut terambil
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"sebelum akun bisnis","code":100,"error_subcode":2108006}}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"r1","media_product_type":"REELS","timestamp":"2026-12-23T11:47:57+0000","insights":{"data":[
				{"name":"reach","values":[{"value":1271}]},{"name":"total_interactions","values":[{"value":52}]},{"name":"saved","values":[{"value":0}]},
				{"name":"ig_reels_avg_watch_time","values":[{"value":21883}]},{"name":"baru","values":[{"value":1}]}]}},{"id":"tanpa","media_product_type":"FEED"}]}`)
		case "/v27.0/me/insights":
			if q.Get("since") != "1000" || q.Get("until") != "2000" || q.Get("metric_type") != "total_value" {
				t.Errorf("%v", q)
			}
			if q.Get("breakdown") == "" {
				fmt.Fprint(w, `{"data":[{"name":"views","total_value":{"value":8604}},{"name":"reach","total_value":{"value":4068}},{"name":"total_interactions","total_value":{"value":405}}]}`)
			} else if small {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"kurang dari 100 pengikut","code":100}}`)
			} else {
				fmt.Fprint(w, `{"data":[{"name":"follows_and_unfollows","total_value":{"breakdowns":[{"results":[{"dimension_values":["FOLLOWER"],"value":12},{"dimension_values":["NON_FOLLOWER"],"value":6}]}]}}]}`)
			}
		}
	})
	p := NewInstagram("i", "s", "r", "v27.0")
	p.Graph = base
	ps, err := p.RecentMetrics(t.Context(), Token{Access: "tok"})
	if err != nil || len(ps) != 2 || strings.Join(limits, ",") != "50,25,10" {
		t.Fatalf("%+v %v %v", ps, err, limits)
	}
	want := Metrics{"reach": 1271, "interactions": 52, "saves": 0, "avg_watch_seconds": 21.88, "engagement_rate": 4.09}
	if ps[0].Format != "reel" || !maps.Equal(ps[0].Metrics, want) || ps[1].Format != "feed" || len(ps[1].Metrics) != 0 {
		t.Fatalf("%+v", ps)
	}
	from, to := time.Unix(1000, 0), time.Unix(2000, 0)
	m, err := p.AccountMetrics(t.Context(), Token{Access: "tok"}, from, to)
	if err != nil || !maps.Equal(m, Metrics{"views": 8604, "reach": 4068, "interactions": 405, "new_followers": 12, "lost_followers": 6}) {
		t.Fatalf("%+v %v", m, err)
	}
	small = true
	if m, err = p.AccountMetrics(t.Context(), Token{Access: "tok"}, from, to); err != nil || len(m) != 3 {
		t.Fatalf("akun kecil: %+v %v", m, err)
	}
	if u := p.MetricsAuthURL("x", false); strings.Contains(u, "comments") || !strings.Contains(u, "manage_insights") {
		t.Fatal(u)
	}
	if !p.CanMeasure("a,instagram_business_manage_insights") || p.CanMeasure("instagram_business_basic") {
		t.Fatal("pemeriksaan izin salah")
	}
}
