package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const youtubeReplyScope = "https://www.googleapis.com/auth/youtube.force-ssl"

func (p *YouTube) ReplyAuthURL(state string) string { return p.authURL(state, youtubeReplyScope) }
func (*YouTube) CanReply(scopes string) bool        { return hasScopes(scopes, youtubeReplyScope) }

// Kuota bawaan 10.000 unit per hari: tiap pemeriksaan minimal 3 unit, tiap balasan 50.
func (*YouTube) ReplyLimits() ReplyLimits { return ReplyLimits{Text: 1000, Every: 5 * time.Minute} }

func (p *YouTube) get(ctx context.Context, t Token, path string, q url.Values, out any) error {
	_, err := call(ctx, request{method: http.MethodGet, url: p.API + "/youtube/v3/" + path + "?" + q.Encode(), bearer: t.Access, classify: classifyYouTube}, out)
	return err
}

func youtubeReason(body []byte) string {
	var v struct {
		Error struct {
			Errors []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &v) != nil || len(v.Error.Errors) == 0 {
		return ""
	}
	return v.Error.Errors[0].Reason
}

const youtubeNoComments = "Komentar di video ini dinonaktifkan"

func classifyYouTube(_ int, body []byte) *Error {
	switch youtubeReason(body) {
	case "quotaExceeded", "dailyLimitExceeded":
		return &Error{Kind: Transient, Msg: "Kuota harian YouTube API habis; pulih tengah malam waktu Pasifik"}
	case "rateLimitExceeded", "userRateLimitExceeded":
		return &Error{Kind: Transient, Msg: "YouTube meminta jeda karena terlalu banyak permintaan"}
	case "commentsDisabled":
		return &Error{Kind: Permanent, Msg: youtubeNoComments}
	}
	return nil
}

type youtubeVideo struct {
	ID      string `json:"id"`
	Snippet struct {
		Title       string    `json:"title"`
		PublishedAt time.Time `json:"publishedAt"`
		Thumbnails  struct {
			Medium struct {
				URL string `json:"url"`
			} `json:"medium"`
		} `json:"thumbnails"`
	} `json:"snippet"`
	Stats map[string]string `json:"statistics"` // angka dikirim sebagai teks
}

func (v youtubeVideo) url() string { return "https://www.youtube.com/watch?v=" + url.QueryEscape(v.ID) }

func (p *YouTube) videos(ctx context.Context, t Token, ids []string) ([]youtubeVideo, error) {
	var v struct {
		Items []youtubeVideo `json:"items"`
	}
	if len(ids) == 0 {
		return nil, nil
	}
	err := p.get(ctx, t, "videos", url.Values{"part": {"snippet,statistics"}, "id": {strings.Join(ids, ",")}, "maxResults": {"50"}}, &v)
	return v.Items, err
}

// uploads mengembalikan video terbaru di channel, terbaru dulu.
func (p *YouTube) uploads(ctx context.Context, t Token, n int) ([]youtubeVideo, error) {
	var ch struct {
		Items []struct {
			Details struct {
				Playlists struct {
					Uploads string `json:"uploads"`
				} `json:"relatedPlaylists"`
			} `json:"contentDetails"`
		} `json:"items"`
	}
	if err := p.get(ctx, t, "channels", url.Values{"part": {"contentDetails"}, "id": {t.Subject}}, &ch); err != nil {
		return nil, err
	}
	if len(ch.Items) == 0 || ch.Items[0].Details.Playlists.Uploads == "" {
		return nil, permanent("Channel YouTube tidak ditemukan")
	}
	var list struct {
		Items []struct {
			Details struct {
				VideoID string `json:"videoId"`
			} `json:"contentDetails"`
		} `json:"items"`
	}
	err := p.get(ctx, t, "playlistItems", url.Values{"part": {"contentDetails"}, "playlistId": {ch.Items[0].Details.Playlists.Uploads}, "maxResults": {strconv.Itoa(n)}}, &list)
	if e, ok := errors.AsType[*Error](err); ok && e.Status == http.StatusNotFound { // channel tanpa video
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, it := range list.Items {
		ids = append(ids, it.Details.VideoID)
	}
	return p.videos(ctx, t, ids)
}

func (p *YouTube) RecentMedia(ctx context.Context, t Token) ([]MediaItem, error) {
	vs, err := p.uploads(ctx, t, 50)
	out := make([]MediaItem, len(vs))
	for i, v := range vs {
		n, _ := strconv.Atoi(v.Stats["commentCount"]) // kosong bila komentar dinonaktifkan
		out[i] = MediaItem{v.ID, v.Snippet.Title, v.Snippet.Thumbnails.Medium.URL, v.url(), n, v.Snippet.PublishedAt}
	}
	return out, err
}

type youtubeComment struct {
	ID      string `json:"id"`
	Snippet struct {
		Text      string    `json:"textOriginal"`
		Display   string    `json:"textDisplay"`
		Author    string    `json:"authorDisplayName"`
		Published time.Time `json:"publishedAt"`
		AuthorID  struct {
			Value string `json:"value"`
		} `json:"authorChannelId"`
	} `json:"snippet"`
}

// textOriginal hanya diberikan kepada penulis komentarnya; textDisplay diminta sebagai teks biasa.
func (c youtubeComment) text() string {
	if c.Snippet.Text != "" {
		return c.Snippet.Text
	}
	return c.Snippet.Display
}

func (c youtubeComment) author() string { return strings.TrimPrefix(c.Snippet.Author, "@") }

type youtubeThread struct {
	Snippet struct {
		Top youtubeComment `json:"topLevelComment"`
	} `json:"snippet"`
	Replies struct {
		Comments []youtubeComment `json:"comments"`
	} `json:"replies"`
}

func (p *YouTube) threads(ctx context.Context, t Token, videoID string, since time.Time, pages int) (out []youtubeThread, err error) {
	q := url.Values{"part": {"snippet,replies"}, "videoId": {videoID}, "order": {"time"}, "maxResults": {"100"}, "textFormat": {"plainText"}}
	for range pages {
		var v struct {
			Items []youtubeThread `json:"items"`
			Next  string          `json:"nextPageToken"`
		}
		if err := p.get(ctx, t, "commentThreads", q, &v); err != nil {
			return nil, err
		}
		out = append(out, v.Items...)
		if n := len(v.Items); n == 0 || v.Next == "" || v.Items[n-1].Snippet.Top.Snippet.Published.Before(since) {
			break
		}
		q.Set("pageToken", v.Next)
	}
	return out, nil
}

func (p *YouTube) Comments(ctx context.Context, t Token, mediaID string, since time.Time) ([]Comment, error) {
	ts, err := p.threads(ctx, t, mediaID, since, 10)
	if e, ok := errors.AsType[*Error](err); ok && e.Msg == youtubeNoComments {
		return nil, nil
	}
	out := make([]Comment, len(ts))
	for i, th := range ts {
		c := th.Snippet.Top
		out[i] = Comment{c.ID, c.text(), c.author(), c.Snippet.AuthorID.Value, c.Snippet.Published}
	}
	return out, err
}

func (p *YouTube) OwnReplies(ctx context.Context, t Token, _ string, media []MediaItem) ([]OwnReply, error) {
	out := []OwnReply{}
	videos := 0
	for _, m := range media {
		if m.Comments == 0 {
			continue
		}
		if videos++; videos > 15 || len(out) >= 60 {
			break
		}
		ts, err := p.threads(ctx, t, m.ID, time.Time{}, 1)
		if err != nil {
			if KindOf(err) != Permanent || ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		for _, th := range ts {
			top := th.Snippet.Top
			if top.Snippet.AuthorID.Value == t.Subject {
				continue
			}
			for _, r := range th.Replies.Comments {
				if text := strings.TrimSpace(r.text()); r.Snippet.AuthorID.Value == t.Subject && text != "" {
					if top.author() != "" {
						text = strings.ReplaceAll(text, "@"+top.author(), "{username}")
					}
					out = append(out, OwnReply{top.ID, top.text(), text})
				}
			}
		}
	}
	return out, nil
}

func (p *YouTube) ReplyComment(ctx context.Context, t Token, commentID, text string) error {
	_, err := call(ctx, request{method: http.MethodPost, url: p.API + "/youtube/v3/comments?part=snippet", bearer: t.Access, classify: classifyYouTube,
		json: map[string]any{"snippet": map[string]string{"parentId": commentID, "textOriginal": text}}}, nil)
	return err
}
