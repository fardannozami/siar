package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// MediaItem adalah post yang sudah ada di platform.
type MediaItem struct {
	ID        string    `json:"id"`
	Caption   string    `json:"caption"`
	Thumbnail string    `json:"thumbnail"`
	URL       string    `json:"url"`
	Comments  int       `json:"comments"` // UnknownCount bila ada tetapi jumlahnya tidak diberikan
	CreatedAt time.Time `json:"created_at"`
}

const UnknownCount = -1

type Comment struct {
	ID, Text, Username, UserID string
	CreatedAt                  time.Time
}

// Replier diimplementasikan platform yang mendukung balasan otomatis.
type Replier interface {
	// ReplyAuthURL meminta izin publikasi sekaligus izin komentar dan pesan.
	ReplyAuthURL(state string) string
	CanReply(scopes string) bool
	RecentMedia(ctx context.Context, t Token) ([]MediaItem, error)
	// Comments mengembalikan komentar tingkat atas sejak waktu tertentu.
	Comments(ctx context.Context, t Token, mediaID string, since time.Time) ([]Comment, error)
	ReplyComment(ctx context.Context, t Token, commentID, text string) error
	ReplyLimits() ReplyLimits
}

type ReplyLimits struct {
	Text  int           // panjang balasan maksimal
	Every time.Duration // jeda minimal antarpemeriksaan; nol = tiap putaran
}

// Messenger diimplementasikan platform yang bisa mengirim DM ke penulis komentar.
type Messenger interface {
	DirectMessage(ctx context.Context, t Token, accountID, commentID, text string) error
	// OwnMessages mengembalikan DM yang ditulis pemilik akun, tanpa pesan lawan bicaranya.
	OwnMessages(ctx context.Context, t Token, username string) ([]string, error)
}

// Selective diimplementasikan platform yang fitur komentar dan metriknya hanya
// ada untuk sebagian jenis akun.
type Selective interface{ Supports(accountID string) bool }

// Supported mengembalikan p sebagai T bila platform dan akunnya mendukung.
func Supported[T any](p Provider, accountID string) (T, bool) {
	v, ok := p.(T)
	if s, limited := p.(Selective); ok && limited && !s.Supports(accountID) {
		return v, false
	}
	return v, ok
}

func hasScopes(granted string, need ...string) bool {
	for _, s := range need {
		if !strings.Contains(","+granted+",", ","+s+",") {
			return false
		}
	}
	return true
}

// OwnReply adalah balasan yang pernah ditulis pemilik akun di bawah komentar orang lain.
type OwnReply struct{ CommentID, Comment, Reply string }

// VoiceSource diimplementasikan platform yang bisa membaca balasan lama pemilik akun.
type VoiceSource interface {
	OwnReplies(ctx context.Context, t Token, username string, media []MediaItem) ([]OwnReply, error)
}

// Undelivered bernilai true bila kegagalan membuktikan pesan belum terkirim:
// platform menolaknya dengan jelas, atau koneksi tidak pernah terbentuk.
func Undelivered(err error) bool {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.NotSent || e.Status >= 400 && e.Status < 500 && e.Status != http.StatusRequestTimeout
	}
	op, ok := errors.AsType[*net.OpError](err)
	return ok && op.Op == "dial"
}

var instagramReplyScopes = []string{"instagram_business_manage_comments", "instagram_business_manage_messages"}

func (p *Instagram) ReplyAuthURL(state string) string {
	return p.authURL(state, append([]string{instagramScopes}, instagramReplyScopes...)...)
}

func (*Instagram) CanReply(scopes string) bool { return hasScopes(scopes, instagramReplyScopes...) }
func (*Instagram) ReplyLimits() ReplyLimits    { return ReplyLimits{Text: 1000} }

// metaTime membaca format waktu Meta, yang offsetnya tanpa titik dua.
type metaTime struct{ time.Time }

func (t *metaTime) UnmarshalJSON(b []byte) (err error) {
	var s string
	if err = json.Unmarshal(b, &s); err == nil && s == "" {
		return nil
	}
	if err == nil {
		t.Time, err = time.Parse("2006-01-02T15:04:05-0700", s)
	}
	if err != nil {
		t.Time, err = time.Parse(time.RFC3339, s)
	}
	return err
}

func (p *Instagram) RecentMedia(ctx context.Context, t Token) ([]MediaItem, error) {
	var v struct {
		Data []struct {
			ID        string   `json:"id"`
			Caption   string   `json:"caption"`
			Type      string   `json:"media_type"`
			Media     string   `json:"media_url"`
			Thumb     string   `json:"thumbnail_url"`
			Permalink string   `json:"permalink"`
			Comments  int      `json:"comments_count"`
			Timestamp metaTime `json:"timestamp"`
		} `json:"data"`
	}
	err := metaGet(ctx, p.Graph+"/"+p.Version+"/me/media", t.Access, url.Values{
		"fields": {"id,caption,media_type,media_url,thumbnail_url,permalink,comments_count,timestamp"}, "limit": {"50"}}, &v)
	out := make([]MediaItem, len(v.Data))
	for i, m := range v.Data {
		out[i] = MediaItem{m.ID, m.Caption, m.Thumb, m.Permalink, m.Comments, m.Timestamp.Time}
		if m.Thumb == "" && m.Type != "VIDEO" {
			out[i].Thumbnail = m.Media
		}
	}
	return out, err
}

func (p *Instagram) Comments(ctx context.Context, t Token, mediaID string, since time.Time) ([]Comment, error) {
	var out []Comment
	q := url.Values{"fields": {"id,text,username,from,timestamp"}, "limit": {"50"}}
	empty := 0
	for range 10 { // terbaru dulu, 50 per halaman
		var v struct {
			Data []struct {
				ID        string   `json:"id"`
				Text      string   `json:"text"`
				Username  string   `json:"username"`
				Timestamp metaTime `json:"timestamp"`
				From      struct {
					ID       string `json:"id"`
					Username string `json:"username"`
				} `json:"from"`
			} `json:"data"`
			Paging struct {
				Next    string `json:"next"`
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"paging"`
		}
		if err := metaGet(ctx, p.Graph+"/"+p.Version+"/"+url.PathEscape(mediaID)+"/comments", t.Access, q, &v); err != nil {
			return nil, err
		}
		for _, c := range v.Data {
			if c.Username == "" {
				c.Username = c.From.Username
			}
			out = append(out, Comment{c.ID, c.Text, c.Username, c.From.ID, c.Timestamp.Time})
		}
		// Meta menyaring komentar yang tidak boleh dilihat aplikasi, jadi halaman
		// kosong belum tentu yang terakhir.
		if len(v.Data) == 0 {
			empty++
		} else {
			empty = 0
		}
		if n := len(v.Data); empty == 3 || n > 0 && v.Data[n-1].Timestamp.Before(since) || v.Paging.Next == "" || v.Paging.Cursors.After == "" {
			break
		}
		q.Set("after", v.Paging.Cursors.After)
	}
	return out, nil
}

// OwnReplies membaca komentar terbaru di post yang punya komentar. Nama penulis
// di dalam balasan diganti {username} supaya tidak terbawa ke orang lain.
func (p *Instagram) OwnReplies(ctx context.Context, t Token, username string, media []MediaItem) ([]OwnReply, error) {
	type person struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	out := []OwnReply{}
	posts := 0
	for _, m := range media {
		if m.Comments == 0 {
			continue
		}
		if posts++; posts > 15 || len(out) >= 60 {
			break
		}
		var v struct {
			Data []struct {
				ID       string `json:"id"`
				Text     string `json:"text"`
				Username string `json:"username"`
				Replies  struct {
					Data []struct {
						Text     string `json:"text"`
						Username string `json:"username"`
						From     person `json:"from"`
					} `json:"data"`
				} `json:"replies"`
			} `json:"data"`
		}
		err := metaGet(ctx, p.Graph+"/"+p.Version+"/"+url.PathEscape(m.ID)+"/comments", t.Access,
			url.Values{"fields": {"id,text,username,replies.limit(10){text,username,from}"}, "limit": {"50"}}, &v)
		if err != nil {
			if KindOf(err) == Auth || ctx.Err() != nil {
				return nil, err
			}
			continue // satu post bermasalah tidak menghentikan yang lain
		}
		for _, c := range v.Data {
			for _, r := range c.Replies.Data {
				own := r.From.ID != "" && r.From.ID == t.Subject || username != "" && (strings.EqualFold(r.Username, username) || strings.EqualFold(r.From.Username, username))
				if text := strings.TrimSpace(r.Text); own && text != "" {
					if c.Username != "" {
						text = strings.ReplaceAll(text, "@"+c.Username, "{username}")
					}
					out = append(out, OwnReply{c.ID, c.Text, text})
				}
			}
		}
	}
	return out, nil
}

func (p *Instagram) OwnMessages(ctx context.Context, t Token, username string) ([]string, error) {
	out := []string{}
	q := url.Values{"platform": {"instagram"}, "fields": {"messages.limit(20){message,from}"}, "limit": {"20"}}
	for range 3 { // seperti komentar, halaman kosong belum tentu yang terakhir
		var v struct {
			Data []struct {
				Messages struct {
					Data []struct {
						Text string `json:"message"`
						From struct {
							ID       string `json:"id"`
							Username string `json:"username"`
						} `json:"from"`
					} `json:"data"`
				} `json:"messages"`
			} `json:"data"`
			Paging struct {
				Next    string `json:"next"`
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"paging"`
		}
		if err := metaGet(ctx, p.Graph+"/"+p.Version+"/me/conversations", t.Access, q, &v); err != nil {
			return out, err
		}
		for _, c := range v.Data {
			for _, m := range c.Messages.Data {
				own := m.From.ID != "" && m.From.ID == t.Subject || username != "" && strings.EqualFold(m.From.Username, username)
				if text := strings.TrimSpace(m.Text); own && text != "" {
					out = append(out, text)
				}
			}
		}
		if v.Paging.Next == "" || v.Paging.Cursors.After == "" {
			break
		}
		q.Set("after", v.Paging.Cursors.After)
	}
	return out, nil
}

func (p *Instagram) ReplyComment(ctx context.Context, t Token, commentID, text string) error {
	_, err := call(ctx, request{method: http.MethodPost, url: p.Graph + "/" + p.Version + "/" + url.PathEscape(commentID) + "/replies",
		bearer: t.Access, json: map[string]string{"message": text}, classify: classifyMeta}, nil)
	return err
}

func (p *Instagram) DirectMessage(ctx context.Context, t Token, accountID, commentID, text string) error {
	_, err := call(ctx, request{method: http.MethodPost, url: p.Graph + "/" + p.Version + "/" + accountID + "/messages",
		bearer: t.Access, classify: classifyMeta, json: map[string]any{
			"recipient": map[string]string{"comment_id": commentID}, "message": map[string]string{"text": text}}}, nil)
	return err
}

// ---- demo: satu post dengan satu komentar baru tiap menit ----

func (p *Demo) ReplyAuthURL(state string) string { return p.AuthURL(state) }
func (*Demo) CanReply(string) bool               { return true }
func (*Demo) ReplyLimits() ReplyLimits           { return ReplyLimits{Text: 1000} }

func (*Demo) RecentMedia(context.Context, Token) ([]MediaItem, error) {
	return []MediaItem{{ID: "demo-post", Caption: "Post contoh", Comments: int(time.Now().Unix() / 60), CreatedAt: time.Now().Add(-time.Hour)}}, nil
}

func (*Demo) Comments(context.Context, Token, string, time.Time) ([]Comment, error) {
	at := time.Now().Truncate(time.Minute)
	id := at.Format("1504")
	return []Comment{{ID: "demo-" + at.Format("200601021504"), Text: "Minta LINK dong kak", Username: "penonton" + id, UserID: id, CreatedAt: at}}, nil
}

func (*Demo) OwnReplies(context.Context, Token, string, []MediaItem) ([]OwnReply, error) {
	return []OwnReply{{"d1", "keren kak!", "makasih yaa kak 🙌"}, {"d2", "mau link nya dong", "{username} udah aku dm yaa"}, {"d3", "ini pakai apa?", "pakai Go aja kak hehe"},
		{"d4", "🔥🔥", "🔥🙌"}, {"d5", "ditunggu part 2", "siapp, minggu depan yaa kak"}}, nil
}

func (*Demo) OwnMessages(context.Context, Token, string) ([]string, error) {
	return []string{"halo kak, boleh banget yaa", "siapp aku cek dulu yaa", "transfer ke rekening 1234567890 ya"}, nil
}

func (*Demo) ReplyComment(context.Context, Token, string, string) error          { return nil }
func (*Demo) DirectMessage(context.Context, Token, string, string, string) error { return nil }
