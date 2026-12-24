package provider

import (
	"context"
	"net/http"
	"time"
)

var tiktokMetricScopes = []string{"video.list", "user.info.stats"}

// TikTok tidak menyediakan API komentar maupun DM, jadi hanya metriknya yang bisa dibaca.
func (p *TikTok) MetricsAuthURL(state string, _ bool) string {
	return p.authURL(state, tiktokMetricScopes...)
}

func (*TikTok) CanMeasure(scopes string) bool { return hasScopes(scopes, tiktokMetricScopes...) }

const tiktokVideoFields = "?fields=id,title,video_description,create_time,share_url,like_count,comment_count,share_count,view_count"

type tiktokVideo struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Caption  string  `json:"video_description"`
	Created  int64   `json:"create_time"`
	URL      string  `json:"share_url"`
	Likes    float64 `json:"like_count"`
	Comments float64 `json:"comment_count"`
	Shares   float64 `json:"share_count"`
	Views    float64 `json:"view_count"`
}

func (v tiktokVideo) post() PostMetrics {
	caption := v.Caption
	if caption == "" {
		caption = v.Title
	}
	m := Metrics{"views": v.Views, "likes": v.Likes, "comments": v.Comments, "shares": v.Shares}
	return PostMetrics{v.ID, caption, v.URL, "video", time.Unix(v.Created, 0), m.engagement("views")}
}

func (p *TikTok) RecentMetrics(ctx context.Context, t Token) ([]PostMetrics, error) {
	out := []PostMetrics{}
	body := map[string]any{"max_count": 20}
	for len(out) < 50 {
		var v struct {
			Videos []tiktokVideo `json:"videos"`
			Cursor int64         `json:"cursor"`
			More   bool          `json:"has_more"`
		}
		if err := p.api(ctx, http.MethodPost, "/v2/video/list/"+tiktokVideoFields, t.Access, body, &v); err != nil {
			return nil, err
		}
		for _, x := range v.Videos {
			out = append(out, x.post())
		}
		if !v.More || len(v.Videos) == 0 {
			break
		}
		body["cursor"] = v.Cursor
	}
	return out[:min(50, len(out))], nil
}

func (p *TikTok) PostMetrics(ctx context.Context, t Token, mediaID string) (PostMetrics, error) {
	var v struct {
		Videos []tiktokVideo `json:"videos"`
	}
	err := p.api(ctx, http.MethodPost, "/v2/video/query/"+tiktokVideoFields, t.Access,
		map[string]any{"filters": map[string]any{"video_ids": []string{mediaID}}}, &v)
	if err != nil {
		return PostMetrics{}, err
	}
	if len(v.Videos) == 0 {
		return PostMetrics{}, permanent("Video tidak ditemukan")
	}
	return v.Videos[0].post(), nil
}

func (*TikTok) AccountMetrics(context.Context, Token, time.Time, time.Time) (Metrics, error) {
	return nil, ErrNoPeriod
}

func (p *TikTok) Followers(ctx context.Context, t Token) (int, error) {
	var v struct {
		User struct {
			N int `json:"follower_count"`
		} `json:"user"`
	}
	err := p.api(ctx, http.MethodGet, "/v2/user/info/?fields=follower_count", t.Access, nil, &v)
	return v.User.N, err
}
