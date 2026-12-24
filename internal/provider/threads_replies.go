package provider

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var threadsReplyScopes = []string{"threads_read_replies", "threads_manage_replies"}

func (p *Threads) ReplyAuthURL(state string) string { return p.authURL(state, threadsReplyScopes...) }
func (*Threads) CanReply(scopes string) bool        { return hasScopes(scopes, threadsReplyScopes...) }

// Threads tidak memberi jumlah balasan di daftar post, jadi tiap post yang punya
// balasan harus dibaca satu per satu; jedanya lebih panjang supaya hemat panggilan.
func (*Threads) ReplyLimits() ReplyLimits { return ReplyLimits{Text: 500, Every: 5 * time.Minute} }

func (p *Threads) RecentMedia(ctx context.Context, t Token) ([]MediaItem, error) {
	var v struct {
		Data []struct {
			ID        string   `json:"id"`
			Text      string   `json:"text"`
			Type      string   `json:"media_type"`
			Media     string   `json:"media_url"`
			Thumb     string   `json:"thumbnail_url"`
			Permalink string   `json:"permalink"`
			Replied   bool     `json:"has_replies"`
			Timestamp metaTime `json:"timestamp"`
		} `json:"data"`
	}
	err := metaGet(ctx, p.Graph+"/v1.0/me/threads", t.Access, url.Values{
		"fields": {"id,text,media_type,media_url,thumbnail_url,permalink,has_replies,timestamp"}, "limit": {"25"}}, &v)
	out := []MediaItem{}
	for _, m := range v.Data {
		if m.Type == "REPOST_FACADE" { // post orang lain yang dibagikan ulang
			continue
		}
		it := MediaItem{ID: m.ID, Caption: m.Text, Thumbnail: m.Thumb, URL: m.Permalink, CreatedAt: m.Timestamp.Time}
		if m.Thumb == "" && m.Type != "VIDEO" {
			it.Thumbnail = m.Media
		}
		if m.Replied {
			it.Comments = UnknownCount
		}
		out = append(out, it)
	}
	return out, err
}

type threadsReply struct {
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	Username  string   `json:"username"`
	Timestamp metaTime `json:"timestamp"`
	Own       bool     `json:"is_reply_owned_by_me"`
	Hidden    string   `json:"hide_status"`
	RepliedTo struct {
		ID string `json:"id"`
	} `json:"replied_to"`
}

func (p *Threads) replies(ctx context.Context, t Token, mediaID, edge string, since time.Time, pages int) (out []threadsReply, err error) {
	q := url.Values{"fields": {"id,text,username,timestamp,is_reply_owned_by_me,hide_status,replied_to"}, "limit": {"50"}, "reverse": {"true"}}
	for range pages { // terbaru dulu
		var v struct {
			Data   []threadsReply `json:"data"`
			Paging struct {
				Next    string `json:"next"`
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"paging"`
		}
		if err := metaGet(ctx, p.Graph+"/v1.0/"+url.PathEscape(mediaID)+"/"+edge, t.Access, q, &v); err != nil {
			return nil, err
		}
		out = append(out, v.Data...)
		if n := len(v.Data); n == 0 || v.Data[n-1].Timestamp.Before(since) || v.Paging.Next == "" || v.Paging.Cursors.After == "" {
			break
		}
		q.Set("after", v.Paging.Cursors.After)
	}
	return out, nil
}

func (p *Threads) Comments(ctx context.Context, t Token, mediaID string, since time.Time) ([]Comment, error) {
	rs, err := p.replies(ctx, t, mediaID, "replies", since, 10)
	if err != nil {
		return nil, err
	}
	out := []Comment{}
	for _, r := range rs {
		switch r.Hidden { // disembunyikan pemilik akun atau orangnya diblokir
		case "HIDDEN", "BLOCKED", "RESTRICTED":
			continue
		}
		c := Comment{ID: r.ID, Text: r.Text, Username: r.Username, CreatedAt: r.Timestamp.Time}
		if r.Own {
			c.UserID = t.Subject
		}
		out = append(out, c)
	}
	return out, nil
}

func (p *Threads) OwnReplies(ctx context.Context, t Token, _ string, media []MediaItem) ([]OwnReply, error) {
	out := []OwnReply{}
	posts := 0
	for _, m := range media {
		if m.Comments == 0 {
			continue
		}
		if posts++; posts > 15 || len(out) >= 60 {
			break
		}
		rs, err := p.replies(ctx, t, m.ID, "conversation", time.Time{}, 1)
		if err != nil {
			if KindOf(err) == Auth || ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		by := map[string]threadsReply{}
		for _, r := range rs {
			by[r.ID] = r
		}
		for _, r := range rs {
			to, ok := by[r.RepliedTo.ID]
			if text := strings.TrimSpace(r.Text); ok && r.Own && !to.Own && text != "" {
				if to.Username != "" {
					text = strings.ReplaceAll(text, "@"+to.Username, "{username}")
				}
				out = append(out, OwnReply{to.ID, to.Text, text})
			}
		}
	}
	return out, nil
}

func (p *Threads) ReplyComment(ctx context.Context, t Token, commentID, text string) error {
	root := p.Graph + "/v1.0/"
	id, err := metaPost(ctx, root+"me/threads", t.Access, url.Values{"media_type": {"TEXT"}, "text": {text}, "reply_to_id": {commentID}})
	if err != nil {
		return notSent(err)
	}
	for wait := time.Second; ; wait *= 2 { // teks biasanya langsung siap
		var v struct {
			Status string `json:"status"`
			Error  string `json:"error_message"`
		}
		if err := metaGet(ctx, root+url.PathEscape(id), t.Access, url.Values{"fields": {"status,error_message"}}, &v); err != nil {
			return notSent(err)
		}
		if v.Status == "FINISHED" {
			break
		}
		if v.Status == "ERROR" || v.Status == "EXPIRED" {
			return notSent(permanent("Threads gagal menyiapkan balasan: %s", v.Error))
		}
		if wait > 4*time.Second {
			return notSent(&Error{Kind: Transient, Status: http.StatusTooEarly, Msg: "Threads belum selesai menyiapkan balasan"})
		}
		select {
		case <-ctx.Done():
			return notSent(ctx.Err())
		case <-time.After(wait):
		}
	}
	_, err = metaPost(ctx, root+"me/threads_publish", t.Access, url.Values{"creation_id": {id}})
	return err
}
