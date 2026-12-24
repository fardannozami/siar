package provider

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const linkedinPage = "urn:li:organization:"

var linkedinReplyScopes = []string{"r_organization_social", "r_organization_social_feed", "w_organization_social_feed"}

// Supports: LinkedIn hanya membuka komentar dan metrik untuk halaman perusahaan.
func (p *LinkedIn) Supports(accountID string) bool {
	return p.Pages && strings.HasPrefix(accountID, linkedinPage)
}

func (p *LinkedIn) ReplyAuthURL(state string) string { return p.authURL(state, linkedinReplyScopes...) }
func (*LinkedIn) CanReply(scopes string) bool        { return hasScopes(scopes, linkedinReplyScopes...) }

// Tingkat akses awal hanya memberi 500 panggilan per hari, sedangkan tiap
// pemeriksaan butuh satu panggilan ditambah satu untuk tiap post.
func (*LinkedIn) ReplyLimits() ReplyLimits { return ReplyLimits{Text: 1000, Every: time.Hour} }

type linkedinPost struct {
	ID         string `json:"id"`
	Commentary string `json:"commentary"`
	Published  int64  `json:"publishedAt"`
}

func (v linkedinPost) url() string { return "https://www.linkedin.com/feed/update/" + v.ID }

var (
	littleHashtag = regexp.MustCompile(`\{hashtag\|\\?#\|([^}]*)\}`)
	littleMention = regexp.MustCompile(`@\[([^\]]*)\]\([^)]*\)`)
	littleEscape  = regexp.MustCompile(`\\([\\|{}@\[\]()<>#*_~])`)
)

// unescapeLittle mengembalikan format "little text" ke teks biasa.
func unescapeLittle(s string) string {
	s = littleHashtag.ReplaceAllString(s, "#$1")
	s = littleMention.ReplaceAllString(s, "$1")
	return littleEscape.ReplaceAllString(s, "$1")
}

func (p *LinkedIn) posts(ctx context.Context, t Token, n int) ([]linkedinPost, error) {
	var v struct {
		Elements []linkedinPost `json:"elements"`
	}
	_, err := call(ctx, request{method: http.MethodGet, bearer: t.Access,
		url:    p.API + "/rest/posts?author=" + url.QueryEscape(t.Subject) + "&q=author&sortBy=CREATED&count=" + strconv.Itoa(n),
		header: map[string]string{"Linkedin-Version": p.Version, "X-Restli-Protocol-Version": "2.0.0", "X-RestLi-Method": "FINDER"}}, &v)
	for i := range v.Elements {
		v.Elements[i].Commentary = unescapeLittle(v.Elements[i].Commentary)
	}
	return v.Elements, err
}

func (p *LinkedIn) RecentMedia(ctx context.Context, t Token) ([]MediaItem, error) {
	ps, err := p.posts(ctx, t, 10)
	out := make([]MediaItem, len(ps))
	for i, v := range ps {
		out[i] = MediaItem{ID: v.ID, Caption: v.Commentary, URL: v.url(), Comments: UnknownCount, CreatedAt: time.UnixMilli(v.Published)}
	}
	return out, err
}

type linkedinComment struct {
	URN     string `json:"commentUrn"`
	Actor   string `json:"actor"`
	Message struct {
		Text string `json:"text"`
	} `json:"message"`
	Created struct {
		Time int64 `json:"time"`
	} `json:"created"`
}

// comments membaca komentar di bawah urn, yaitu sebuah post atau komentar.
func (p *LinkedIn) comments(ctx context.Context, t Token, urn string, pages int) (out []linkedinComment, err error) {
	const size = 100
	for page := range pages {
		var v struct {
			Elements []linkedinComment `json:"elements"`
		}
		if _, err := p.rest(ctx, http.MethodGet, "socialActions/"+url.QueryEscape(urn)+"/comments?start="+strconv.Itoa(page*size)+"&count="+strconv.Itoa(size), t.Access, nil, &v); err != nil {
			return nil, err
		}
		out = append(out, v.Elements...)
		if len(v.Elements) < size {
			break
		}
	}
	return out, nil
}

func (p *LinkedIn) Comments(ctx context.Context, t Token, mediaID string, since time.Time) ([]Comment, error) {
	cs, err := p.comments(ctx, t, mediaID, 5)
	out := []Comment{}
	for _, c := range cs {
		// Nama penulis tidak diberikan, hanya URN-nya.
		if at := time.UnixMilli(c.Created.Time); !at.Before(since) {
			out = append(out, Comment{ID: c.URN, Text: c.Message.Text, UserID: c.Actor, CreatedAt: at})
		}
	}
	slices.SortStableFunc(out, func(a, b Comment) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, err
}

func (p *LinkedIn) OwnReplies(ctx context.Context, t Token, _ string, media []MediaItem) ([]OwnReply, error) {
	out := []OwnReply{}
	calls := 0
	for _, m := range media[:min(5, len(media))] {
		cs, err := p.comments(ctx, t, m.ID, 1)
		for _, c := range cs {
			if c.Actor == t.Subject {
				continue
			}
			if calls++; calls > 20 { // hemat kuota harian
				return out, nil
			}
			var rs []linkedinComment
			if rs, err = p.comments(ctx, t, c.URN, 1); err != nil {
				break
			}
			for _, r := range rs {
				if text := strings.TrimSpace(r.Message.Text); r.Actor == t.Subject && text != "" {
					out = append(out, OwnReply{c.URN, c.Message.Text, text})
				}
			}
		}
		if err != nil && (KindOf(err) != Permanent || ctx.Err() != nil) {
			return nil, err
		}
	}
	return out, nil
}

func (p *LinkedIn) ReplyComment(ctx context.Context, t Token, commentID, text string) error {
	// urn:li:comment:(urn:li:activity:123,456)
	object, _, ok := strings.Cut(strings.TrimPrefix(commentID, "urn:li:comment:("), ",")
	if !ok || !strings.HasPrefix(object, "urn:li:") {
		return notSent(permanent("ID komentar LinkedIn tidak dikenali"))
	}
	_, err := p.rest(ctx, http.MethodPost, "socialActions/"+url.QueryEscape(commentID)+"/comments", t.Access, map[string]any{
		"actor": t.Subject, "object": object, "message": map[string]string{"text": text}, "parentComment": commentID,
	}, nil)
	return err
}
