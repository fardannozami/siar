package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTikTokMetrics(t *testing.T) {
	const video = `{"id":"v1","video_description":"Halo","create_time":1798000000,"share_url":"https://t/1","view_count":100,"like_count":6,"comment_count":3,"share_count":1}`
	base := server(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Cursor  int64
			Max     int `json:"max_count"`
			Filters struct {
				IDs []string `json:"video_ids"`
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		data := ""
		switch r.URL.Path {
		case "/v2/video/list/":
			if body.Max != 20 || !strings.Contains(r.URL.Query().Get("fields"), "view_count") {
				t.Error(r.URL, body)
			}
			data = `{"videos":[` + video + `],"cursor":77,"has_more":true}`
			if body.Cursor == 77 {
				data = `{"videos":[{"id":"v0","title":"Judul saja"}],"cursor":78,"has_more":false}`
			}
		case "/v2/video/query/":
			data = `{"videos":[]}`
			if len(body.Filters.IDs) == 1 && body.Filters.IDs[0] == "v1" {
				data = `{"videos":[` + video + `]}`
			}
		case "/v2/user/info/":
			data = `{"user":{"follower_count":55}}`
		}
		fmt.Fprintf(w, `{"data":%s,"error":{"code":"ok"}}`, data)
	})
	p := NewTikTok("i", "s", "r")
	p.API = base
	tok := Token{Access: "tok"}
	want := Metrics{"views": 100, "likes": 6, "comments": 3, "shares": 1, "interactions": 10, "engagement_rate": 10}
	ps, err := p.RecentMetrics(t.Context(), tok)
	if err != nil || len(ps) != 2 || !maps.Equal(ps[0].Metrics, want) || ps[1].Caption != "Judul saja" || ps[0].CreatedAt.Unix() != 1798000000 {
		t.Fatalf("%+v %v", ps, err)
	}
	if one, err := p.PostMetrics(t.Context(), tok, "v1"); err != nil || !maps.Equal(one.Metrics, want) {
		t.Fatalf("%+v %v", one, err)
	}
	if _, err := p.PostMetrics(t.Context(), tok, "orang-lain"); KindOf(err) != Permanent {
		t.Fatal(err)
	}
	if _, err := p.AccountMetrics(t.Context(), tok, time.Time{}, time.Now()); !errors.Is(err, ErrNoPeriod) {
		t.Fatal(err)
	}
	if n, err := p.Followers(t.Context(), tok); n != 55 || err != nil {
		t.Fatal(n, err)
	}
	if !p.CanMeasure("user.info.basic,video.list,user.info.stats") || p.CanMeasure("user.info.basic,video.publish") {
		t.Fatal("pemeriksaan izin salah")
	}
	if !strings.Contains(p.AuthURL("x"), "disable_auto_auth=1") {
		t.Fatal("halaman izin harus selalu tampil", p.AuthURL("x"))
	}
	if strings.Contains(p.AuthURL("x"), "video.list") || !strings.Contains(p.MetricsAuthURL("x", true), "video.publish%2Cvideo.list%2Cuser.info.stats") {
		t.Fatal(p.MetricsAuthURL("x", true))
	}
}
