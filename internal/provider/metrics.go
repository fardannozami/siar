package provider

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Metrics memetakan nama metrik ke nilainya. Metrik yang tidak diberikan
// platform tidak ada di peta, supaya tidak tertukar dengan nol.
type Metrics map[string]float64

// PostMetrics adalah angka seumur hidup sebuah post.
type PostMetrics struct {
	ID, Caption, URL string
	Format           string // reel | feed | story | thread | video | post
	CreatedAt        time.Time
	Metrics          Metrics
}

// Analyst diimplementasikan platform yang menyediakan metrik.
type Analyst interface {
	// MetricsAuthURL meminta izin publikasi dan metrik; replies menyertakan izin komentar dan pesan.
	MetricsAuthURL(state string, replies bool) string
	CanMeasure(scopes string) bool
	// RecentMetrics mengembalikan paling banyak 50 post, terbaru dulu.
	RecentMetrics(ctx context.Context, t Token) ([]PostMetrics, error)
	PostMetrics(ctx context.Context, t Token, mediaID string) (PostMetrics, error)
	// AccountMetrics mengembalikan ErrNoPeriod bila platform tidak punya data per rentang waktu.
	AccountMetrics(ctx context.Context, t Token, from, to time.Time) (Metrics, error)
	Followers(ctx context.Context, t Token) (int, error)
}

var ErrNoPeriod = errors.New("platform ini tidak menyediakan metrik akun per rentang waktu")

const instagramMetricScope = "instagram_business_manage_insights"

func (p *Instagram) MetricsAuthURL(state string, replies bool) string {
	scopes := []string{instagramScopes, instagramMetricScope}
	if replies {
		scopes = append(scopes, instagramReplyScopes...)
	}
	return p.authURL(state, scopes...)
}

func (*Instagram) CanMeasure(scopes string) bool {
	return hasScopes(scopes, instagramMetricScope)
}

// instagramMetrics: nama Meta -> nama Siar beserta pengalinya. Lewat field
// expansion, metrik yang tidak cocok dengan jenis post dilewati tanpa error.
var instagramMetrics = map[string]struct {
	name  string
	scale float64
}{
	"views": {"views", 1}, "reach": {"reach", 1}, "likes": {"likes", 1}, "comments": {"comments", 1},
	"saved": {"saves", 1}, "saves": {"saves", 1}, "shares": {"shares", 1}, "total_interactions": {"interactions", 1},
	"follows": {"follows", 1}, "profile_visits": {"profile_visits", 1}, "accounts_engaged": {"accounts_engaged", 1},
	"ig_reels_avg_watch_time": {"avg_watch_seconds", .001}, "ig_reels_video_view_total_time": {"total_watch_seconds", .001},
	"reels_skip_rate": {"skip_rate", 1},
}

const instagramMetricFields = "id,caption,media_product_type,permalink,timestamp,insights.metric(views,reach,likes,comments,saved,shares," +
	"total_interactions,follows,profile_visits,ig_reels_avg_watch_time,ig_reels_video_view_total_time,reels_skip_rate)"

type instagramInsights struct {
	Data []struct {
		Name   string `json:"name"`
		Values []struct {
			Value float64 `json:"value"`
		} `json:"values"`
		Total *struct {
			Value      float64 `json:"value"`
			Breakdowns []struct {
				Results []struct {
					Dimensions []string `json:"dimension_values"`
					Value      float64  `json:"value"`
				} `json:"results"`
			} `json:"breakdowns"`
		} `json:"total_value"`
	} `json:"data"`
}

func (in instagramInsights) metrics() Metrics {
	out := Metrics{}
	for _, d := range in.Data {
		m, ok := instagramMetrics[d.Name]
		switch {
		case !ok:
		case d.Total != nil:
			out[m.name] = round(d.Total.Value * m.scale)
		case len(d.Values) > 0:
			out[m.name] = round(d.Values[0].Value * m.scale)
		}
	}
	if out["reach"] > 0 {
		if n, ok := out["interactions"]; ok {
			out["engagement_rate"] = round(n / out["reach"] * 100)
		}
	}
	return out
}

func round(v float64) float64 { return math.Round(v*100) / 100 }

type instagramMeasured struct {
	ID        string            `json:"id"`
	Caption   string            `json:"caption"`
	Product   string            `json:"media_product_type"`
	Permalink string            `json:"permalink"`
	Timestamp metaTime          `json:"timestamp"`
	Insights  instagramInsights `json:"insights"`
}

func (m instagramMeasured) post() PostMetrics {
	format := strings.ToLower(m.Product)
	if format == "reels" {
		format = "reel"
	}
	return PostMetrics{m.ID, m.Caption, m.Permalink, format, m.Timestamp.Time, m.Insights.metrics()}
}

func (p *Instagram) RecentMetrics(ctx context.Context, t Token) ([]PostMetrics, error) {
	var err error
	// Satu post dari masa sebelum akun menjadi akun bisnis membuat seluruh
	// permintaan ditolak. Urutannya terbaru dulu, jadi perkecil sampai lolos.
	for _, limit := range []string{"50", "25", "10", "5", "1"} {
		var v struct {
			Data []instagramMeasured `json:"data"`
		}
		err = metaGet(ctx, p.Graph+"/"+p.Version+"/me/media", t.Access, url.Values{"fields": {instagramMetricFields}, "limit": {limit}}, &v)
		if err == nil {
			out := make([]PostMetrics, len(v.Data))
			for i, m := range v.Data {
				out[i] = m.post()
			}
			return out, nil
		}
		if e, ok := errors.AsType[*Error](err); !ok || e.Kind != Permanent || e.Status != 400 {
			break
		}
	}
	return nil, err
}

func (p *Instagram) PostMetrics(ctx context.Context, t Token, mediaID string) (PostMetrics, error) {
	var v instagramMeasured
	err := metaGet(ctx, p.Graph+"/"+p.Version+"/"+url.PathEscape(mediaID), t.Access, url.Values{"fields": {instagramMetricFields}}, &v)
	return v.post(), err
}

func (p *Instagram) AccountMetrics(ctx context.Context, t Token, from, to time.Time) (Metrics, error) {
	query := func(metric string, kv ...string) (v instagramInsights, err error) {
		q := url.Values{"metric": {metric}, "metric_type": {"total_value"}, "period": {"day"},
			"since": {strconv.FormatInt(from.Unix(), 10)}, "until": {strconv.FormatInt(to.Unix(), 10)}}
		for i := 0; i < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		err = metaGet(ctx, p.Graph+"/"+p.Version+"/me/insights", t.Access, q, &v)
		return v, err
	}
	v, err := query("views,reach,accounts_engaged,total_interactions,likes,comments,saves,shares")
	if err != nil {
		return nil, err
	}
	out := v.metrics()
	delete(out, "engagement_rate") // jangkauan akun mencakup iklan dan story, jadi tidak sebanding dengan post
	// Tidak diberikan untuk akun di bawah 100 pengikut; metrik lain tetap berguna.
	f, err := query("follows_and_unfollows", "breakdown", "follow_type")
	if err != nil {
		if KindOf(err) == Permanent {
			return out, nil
		}
		return nil, err
	}
	for _, d := range f.Data {
		if d.Total == nil {
			continue
		}
		for _, b := range d.Total.Breakdowns {
			for _, r := range b.Results {
				// FOLLOWER sama persis dengan jumlah follower_count (pengikut baru).
				switch strings.Join(r.Dimensions, "") {
				case "FOLLOWER":
					out["new_followers"] = r.Value
				case "NON_FOLLOWER":
					out["lost_followers"] = r.Value
				}
			}
		}
	}
	return out, nil
}

func (p *Instagram) Followers(ctx context.Context, t Token) (int, error) {
	var v struct {
		N int `json:"followers_count"`
	}
	err := metaGet(ctx, p.Graph+"/"+p.Version+"/me", t.Access, url.Values{"fields": {"followers_count"}}, &v)
	return v.N, err
}

// ---- demo ----

func (p *Demo) MetricsAuthURL(state string, _ bool) string { return p.AuthURL(state) }
func (*Demo) CanMeasure(string) bool                       { return true }

func (*Demo) RecentMetrics(context.Context, Token) ([]PostMetrics, error) {
	return []PostMetrics{demoPost}, nil
}

func (*Demo) PostMetrics(context.Context, Token, string) (PostMetrics, error) { return demoPost, nil }

func (*Demo) AccountMetrics(context.Context, Token, time.Time, time.Time) (Metrics, error) {
	return Metrics{"views": 1000, "reach": 400, "new_followers": 5}, nil
}
func (*Demo) Followers(context.Context, Token) (int, error) { return 100, nil }

var demoPost = PostMetrics{"demo-post", "Post contoh", "", "feed", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	Metrics{"views": 120, "reach": 80, "likes": 8, "interactions": 10, "engagement_rate": 12.5}}
