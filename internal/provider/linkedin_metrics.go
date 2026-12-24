package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var linkedinMetricScopes = []string{"r_organization_social", "rw_organization_admin"}

func (p *LinkedIn) MetricsAuthURL(state string, replies bool) string {
	scopes := linkedinMetricScopes
	if replies {
		scopes = append([]string{"rw_organization_admin"}, linkedinReplyScopes...)
	}
	return p.authURL(state, scopes...)
}

func (*LinkedIn) CanMeasure(scopes string) bool { return hasScopes(scopes, linkedinMetricScopes...) }

type linkedinStats struct {
	Share string `json:"share"`
	UGC   string `json:"ugcPost"`
	Total struct {
		Impressions float64 `json:"impressionCount"`
		Unique      float64 `json:"uniqueImpressionsCount"`
		Clicks      float64 `json:"clickCount"`
		Likes       float64 `json:"likeCount"`
		Comments    float64 `json:"commentCount"`
		Shares      float64 `json:"shareCount"`
	} `json:"totalShareStatistics"`
}

func (s linkedinStats) metrics() Metrics {
	return Metrics{"views": s.Total.Impressions, "reach": s.Total.Unique, "clicks": s.Total.Clicks,
		"likes": s.Total.Likes, "comments": s.Total.Comments, "shares": s.Total.Shares}
}

func (p *LinkedIn) stats(ctx context.Context, t Token, filter string) ([]linkedinStats, error) {
	var v struct {
		Elements []linkedinStats `json:"elements"`
	}
	_, err := p.rest(ctx, http.MethodGet, "organizationalEntityShareStatistics?q=organizationalEntity&organizationalEntity="+
		url.QueryEscape(t.Subject)+filter, t.Access, nil, &v)
	return v.Elements, err
}

func (p *LinkedIn) measure(ctx context.Context, t Token, ps []linkedinPost) ([]PostMetrics, error) {
	ids := map[string][]string{}
	for _, v := range ps {
		kind := "shares"
		if strings.HasPrefix(v.ID, "urn:li:ugcPost:") {
			kind = "ugcPosts"
		}
		ids[kind] = append(ids[kind], url.QueryEscape(v.ID))
	}
	found := map[string]Metrics{}
	for kind, list := range ids {
		es, err := p.stats(ctx, t, "&"+kind+"=List("+strings.Join(list, ",")+")")
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			found[e.Share+e.UGC] = e.metrics()
		}
	}
	out := make([]PostMetrics, len(ps))
	for i, v := range ps {
		m, ok := found[v.ID]
		if !ok { // LinkedIn melewati post tanpa aktivitas
			m = linkedinStats{}.metrics()
		}
		out[i] = PostMetrics{v.ID, v.Commentary, v.url(), "post", time.UnixMilli(v.Published), m.engagement("reach")}
	}
	return out, nil
}

func (p *LinkedIn) RecentMetrics(ctx context.Context, t Token) ([]PostMetrics, error) {
	ps, err := p.posts(ctx, t, 50)
	if err != nil {
		return nil, err
	}
	return p.measure(ctx, t, ps)
}

func (p *LinkedIn) PostMetrics(ctx context.Context, t Token, mediaID string) (PostMetrics, error) {
	var v linkedinPost
	if _, err := p.rest(ctx, http.MethodGet, "posts/"+url.QueryEscape(mediaID), t.Access, nil, &v); err != nil {
		return PostMetrics{}, err
	}
	v.Commentary = unescapeLittle(v.Commentary)
	ms, err := p.measure(ctx, t, []linkedinPost{v})
	if err != nil {
		return PostMetrics{}, err
	}
	return ms[0], nil
}

func (p *LinkedIn) AccountMetrics(ctx context.Context, t Token, from, to time.Time) (Metrics, error) {
	// Statistik dihitung per hari UTC; akhir rentangnya tidak ikut dihitung.
	const day = 24 * time.Hour
	start, end := from.UTC().Truncate(day), to.Add(time.Second).UTC().Truncate(day)
	if !end.After(start) {
		end = start.Add(day)
	}
	es, err := p.stats(ctx, t, fmt.Sprintf("&timeIntervals=(timeRange:(start:%d,end:%d),timeGranularityType:DAY)", start.UnixMilli(), end.UnixMilli()))
	if err != nil {
		return nil, err
	}
	out := linkedinStats{}.metrics()
	for _, e := range es {
		for k, n := range e.metrics() {
			out[k] += n
		}
	}
	delete(out, "reach") // orang yang sama dihitung lagi tiap hari, jadi tidak boleh dijumlahkan
	return out.engagement("views"), nil
}

func (p *LinkedIn) Followers(ctx context.Context, t Token) (int, error) {
	var v struct {
		N int `json:"firstDegreeSize"`
	}
	_, err := p.rest(ctx, http.MethodGet, "networkSizes/"+url.QueryEscape(t.Subject)+"?edgeType=COMPANY_FOLLOWED_BY_MEMBER", t.Access, nil, &v)
	return v.N, err
}
