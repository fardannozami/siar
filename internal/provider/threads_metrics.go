package provider

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

const threadsMetricScope = "threads_manage_insights"

func (p *Threads) MetricsAuthURL(state string, replies bool) string {
	scopes := []string{threadsMetricScope}
	if replies {
		scopes = append(scopes, threadsReplyScopes...)
	}
	return p.authURL(state, scopes...)
}

func (*Threads) CanMeasure(scopes string) bool { return hasScopes(scopes, threadsMetricScope) }

var threadsMetrics = map[string]string{"views": "views", "likes": "likes", "replies": "comments", "reposts": "reposts", "quotes": "quotes", "shares": "shares"}

const threadsMetricFields = "id,text,media_type,permalink,timestamp,insights.metric(views,likes,replies,reposts,quotes,shares)"

type threadsMeasured struct {
	ID        string            `json:"id"`
	Text      string            `json:"text"`
	Type      string            `json:"media_type"`
	Permalink string            `json:"permalink"`
	Timestamp metaTime          `json:"timestamp"`
	Insights  instagramInsights `json:"insights"`
}

func (m threadsMeasured) post() PostMetrics {
	out := Metrics{}
	for _, d := range m.Insights.Data {
		if name, ok := threadsMetrics[d.Name]; ok && len(d.Values) > 0 {
			out[name] = d.Values[0].Value
		}
	}
	return PostMetrics{m.ID, m.Text, m.Permalink, "thread", m.Timestamp.Time, out.engagement("views")}
}

// engagement menambahkan jumlah interaksi dan persentasenya terhadap dasar base.
func (m Metrics) engagement(base string) Metrics {
	sum, any := 0.0, false
	for _, k := range []string{"likes", "comments", "reposts", "quotes", "shares", "clicks"} {
		n, ok := m[k]
		sum, any = sum+n, any || ok
	}
	if any {
		m["interactions"] = sum
		if m[base] > 0 {
			m["engagement_rate"] = round(sum / m[base] * 100)
		}
	}
	return m
}

func (p *Threads) RecentMetrics(ctx context.Context, t Token) ([]PostMetrics, error) {
	var v struct {
		Data []threadsMeasured `json:"data"`
	}
	err := metaGet(ctx, p.Graph+"/v1.0/me/threads", t.Access, url.Values{"fields": {threadsMetricFields}, "limit": {"50"}}, &v)
	out := []PostMetrics{}
	for _, m := range v.Data {
		if m.Type != "REPOST_FACADE" {
			out = append(out, m.post())
		}
	}
	return out, err
}

func (p *Threads) PostMetrics(ctx context.Context, t Token, mediaID string) (PostMetrics, error) {
	var v threadsMeasured
	err := metaGet(ctx, p.Graph+"/v1.0/"+url.PathEscape(mediaID), t.Access, url.Values{"fields": {threadsMetricFields}}, &v)
	return v.post(), err
}

// threadsInsightsStart adalah waktu paling awal yang diterima Threads.
var threadsInsightsStart = time.Unix(1712991600, 0)

func (p *Threads) AccountMetrics(ctx context.Context, t Token, from, to time.Time) (Metrics, error) {
	if from.Before(threadsInsightsStart) {
		from = threadsInsightsStart
	}
	if !to.After(from) {
		return Metrics{}, nil
	}
	var v instagramInsights
	err := metaGet(ctx, p.Graph+"/v1.0/me/threads_insights", t.Access, url.Values{
		"metric": {"views,likes,replies,reposts,quotes"},
		"since":  {strconv.FormatInt(from.Unix(), 10)}, "until": {strconv.FormatInt(to.Unix(), 10)}}, &v)
	out := Metrics{}
	for _, d := range v.Data {
		name, ok := threadsMetrics[d.Name]
		if !ok {
			continue
		}
		if d.Name == "views" { // di tingkat akun, Threads menghitung kunjungan profil
			name = "profile_views"
		}
		if d.Total != nil {
			out[name] = d.Total.Value
			continue
		}
		out[name] = 0
		for _, day := range d.Values {
			out[name] += day.Value
		}
	}
	return out, err
}

func (p *Threads) Followers(ctx context.Context, t Token) (int, error) {
	var v instagramInsights
	err := metaGet(ctx, p.Graph+"/v1.0/me/threads_insights", t.Access, url.Values{"metric": {"followers_count"}}, &v)
	for _, d := range v.Data {
		if d.Total != nil {
			return int(d.Total.Value), err
		}
	}
	return 0, err
}
