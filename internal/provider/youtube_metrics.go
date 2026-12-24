package provider

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const youtubeMetricScope = "https://www.googleapis.com/auth/yt-analytics.readonly"

func (p *YouTube) MetricsAuthURL(state string, replies bool) string {
	scopes := []string{youtubeMetricScope}
	if replies {
		scopes = append(scopes, youtubeReplyScope)
	}
	return p.authURL(state, scopes...)
}

func (*YouTube) CanMeasure(scopes string) bool { return hasScopes(scopes, youtubeMetricScope) }

const youtubeMetricNames = "views,likes,comments,shares,estimatedMinutesWatched,averageViewDuration,averageViewPercentage,subscribersGained,subscribersLost"

// report menjalankan laporan YouTube Analytics; hasilnya kosong bila belum ada data.
func (p *YouTube) report(ctx context.Context, t Token, from, to string, extra url.Values) ([]map[string]any, error) {
	q := url.Values{"ids": {"channel==MINE"}, "startDate": {from}, "endDate": {to}, "metrics": {youtubeMetricNames}}
	for k, v := range extra {
		q[k] = v
	}
	var v struct {
		Columns []struct {
			Name string `json:"name"`
		} `json:"columnHeaders"`
		Rows [][]any `json:"rows"`
	}
	if _, err := call(ctx, request{method: http.MethodGet, url: p.Analytics + "/v2/reports?" + q.Encode(), bearer: t.Access, classify: classifyYouTube}, &v); err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, row := range v.Rows {
		m := map[string]any{}
		for i, c := range v.Columns {
			if i < len(row) {
				m[c.Name] = row[i]
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// copyMetrics menyalin angka laporan: pasangan nama YouTube dan nama Siar.
func copyMetrics(to Metrics, from map[string]any, names ...string) {
	for i := 0; i < len(names); i += 2 {
		if n, ok := from[names[i]].(float64); ok {
			to[names[i+1]] = round(n)
		}
	}
	if n, ok := from["estimatedMinutesWatched"].(float64); ok {
		to["total_watch_seconds"] = n * 60
	}
}

func (p *YouTube) measure(ctx context.Context, t Token, vs []youtubeVideo) ([]PostMetrics, error) {
	out := make([]PostMetrics, len(vs))
	index := map[string]int{}
	var ids []string
	for i, v := range vs {
		m := Metrics{}
		for from, to := range map[string]string{"viewCount": "views", "likeCount": "likes", "commentCount": "comments"} {
			if n, err := strconv.ParseFloat(v.Stats[from], 64); err == nil {
				m[to] = n
			}
		}
		out[i] = PostMetrics{v.ID, v.Snippet.Title, v.url(), "video", v.Snippet.PublishedAt, m}
		index[v.ID], ids = i, append(ids, v.ID)
	}
	if len(ids) > 0 {
		rows, err := p.report(ctx, t, "2005-02-14", time.Now().In(pacific).Format(time.DateOnly), url.Values{
			"dimensions": {"video"}, "filters": {"video==" + strings.Join(ids, ",")}, "sort": {"-views"}, "maxResults": {"50"}})
		// Tanpa Analytics (mis. API-nya belum diaktifkan), angka dasarnya tetap berguna.
		if err != nil && KindOf(err) != Permanent {
			return nil, err
		}
		for _, r := range rows {
			id, _ := r["video"].(string)
			if i, ok := index[id]; ok {
				copyMetrics(out[i].Metrics, r, "shares", "shares", "averageViewDuration", "avg_watch_seconds",
					"averageViewPercentage", "avg_view_percent", "subscribersGained", "follows")
			}
		}
	}
	for i := range out {
		out[i].Metrics.engagement("views")
	}
	return out, nil
}

func (p *YouTube) RecentMetrics(ctx context.Context, t Token) ([]PostMetrics, error) {
	vs, err := p.uploads(ctx, t, 50)
	if err != nil {
		return nil, err
	}
	return p.measure(ctx, t, vs)
}

func (p *YouTube) PostMetrics(ctx context.Context, t Token, mediaID string) (PostMetrics, error) {
	vs, err := p.videos(ctx, t, []string{mediaID})
	if err != nil {
		return PostMetrics{}, err
	}
	if len(vs) == 0 {
		return PostMetrics{}, permanent("Video tidak ditemukan")
	}
	ms, err := p.measure(ctx, t, vs[:1])
	if err != nil {
		return PostMetrics{}, err
	}
	return ms[0], nil
}

// pacific adalah zona waktu yang dipakai YouTube untuk memotong hari.
var pacific = func() *time.Location {
	if l, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return l
	}
	return time.FixedZone("PST", -8*3600)
}()

func (p *YouTube) AccountMetrics(ctx context.Context, t Token, from, to time.Time) (Metrics, error) {
	// Laporan hanya mengenal hari utuh dan kedua ujungnya ikut dihitung. Hari
	// terakhir dilepas supaya rentang yang bersambung tidak tumpang tindih.
	start := from.In(pacific).Format(time.DateOnly)
	end := max(start, to.Add(time.Second).In(pacific).AddDate(0, 0, -1).Format(time.DateOnly))
	rows, err := p.report(ctx, t, start, end, nil)
	out := Metrics{}
	if err != nil || len(rows) == 0 {
		return out, err
	}
	copyMetrics(out, rows[0], "views", "views", "likes", "likes", "comments", "comments", "shares", "shares",
		"averageViewDuration", "avg_watch_seconds", "averageViewPercentage", "avg_view_percent",
		"subscribersGained", "new_followers", "subscribersLost", "lost_followers")
	return out.engagement("views"), nil
}

func (p *YouTube) Followers(ctx context.Context, t Token) (int, error) {
	var v struct {
		Items []struct {
			Stats struct {
				N string `json:"subscriberCount"`
			} `json:"statistics"`
		} `json:"items"`
	}
	if err := p.get(ctx, t, "channels", url.Values{"part": {"statistics"}, "id": {t.Subject}}, &v); err != nil || len(v.Items) == 0 {
		return 0, err
	}
	n, _ := strconv.Atoi(v.Items[0].Stats.N)
	return n, nil
}
