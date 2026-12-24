package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

type Threads struct {
	ClientID, Secret, Redirect string
	AuthBase, Graph            string
}

func NewThreads(id, secret, redirect string) *Threads {
	return &Threads{id, secret, redirect, "https://threads.com", "https://graph.threads.com"}
}

type threadsSettings struct {
	Topic       string `json:"topic"`
	AIGenerated bool   `json:"ai_generated"`
}

func (*Threads) ID() string                   { return "threads" }
func (*Threads) Name() string                 { return "Threads" }
func (*Threads) RefreshBefore() time.Duration { return 30 * 24 * time.Hour }

const threadsScopes = "threads_basic,threads_content_publish"

func (p *Threads) AuthURL(state string) string { return p.authURL(state) }

func (p *Threads) authURL(state string, extra ...string) string {
	return p.AuthBase + "/oauth/authorize?" + url.Values{
		"client_id": {p.ClientID}, "redirect_uri": {p.Redirect}, "response_type": {"code"},
		"scope": {strings.Join(append([]string{threadsScopes}, extra...), ",")}, "state": {state},
	}.Encode()
}

func (p *Threads) Exchange(ctx context.Context, code string) (Token, error) {
	var short, long metaToken
	if _, err := call(ctx, request{method: http.MethodPost, url: p.Graph + "/oauth/access_token", classify: classifyMeta, form: url.Values{
		"client_id": {p.ClientID}, "client_secret": {p.Secret}, "grant_type": {"authorization_code"},
		"redirect_uri": {p.Redirect}, "code": {strings.TrimSuffix(code, "#_")},
	}}, &short); err != nil {
		return Token{}, err
	}
	if err := metaGet(ctx, p.Graph+"/access_token", short.Access, url.Values{"grant_type": {"th_exchange_token"}, "client_secret": {p.Secret}}, &long); err != nil {
		return Token{}, err
	}
	// Respons token tidak menyebut izin yang diberikan. Gagal membacanya hanya
	// membuat fitur tambahan terkunci, bukan menggagalkan penghubungan.
	var info struct {
		Data struct {
			Scopes []string `json:"scopes"`
		} `json:"data"`
	}
	_ = metaGet(ctx, p.Graph+"/debug_token", long.Access, url.Values{"input_token": {long.Access}}, &info)
	return Token{Access: long.Access, ExpiresAt: expiry(long.Expires), Subject: short.UserID.String(), Scopes: strings.Join(info.Data.Scopes, ",")}, nil
}

func (p *Threads) Refresh(ctx context.Context, t Token) (Token, error) {
	var v metaToken
	err := metaGet(ctx, p.Graph+"/refresh_access_token", t.Access, url.Values{"grant_type": {"th_refresh_token"}}, &v)
	return Token{Access: v.Access, ExpiresAt: expiry(v.Expires)}, refreshFailed(err)
}

func (p *Threads) Accounts(ctx context.Context, t Token) ([]Account, error) {
	var v struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
		Picture  string `json:"threads_profile_picture_url"`
	}
	if err := metaGet(ctx, p.Graph+"/v1.0/"+url.PathEscape(t.Subject), t.Access, url.Values{"fields": {"id,username,name,threads_profile_picture_url"}}, &v); err != nil {
		return nil, err
	}
	if v.Name == "" {
		v.Name = v.Username
	}
	return []Account{{v.ID, v.Name, v.Username, v.Picture}}, nil
}

// threadsLength menghitung emoji sebagai jumlah byte UTF-8, sesuai aturan Threads.
func threadsLength(s string) (n int) {
	for _, r := range s {
		if r >= 0x1F000 {
			n += utf8.RuneLen(r)
		} else {
			n++
		}
	}
	return n
}

func (*Threads) Validate(p Post) (errs []string) {
	s, err := settings[threadsSettings](p)
	if err != nil {
		return []string{"pengaturan tidak valid"}
	}
	if strings.TrimSpace(p.Content) == "" && len(p.Media) == 0 {
		errs = append(errs, "isi teks atau media")
	}
	if threadsLength(p.Content) > 500 {
		errs = append(errs, "teks maksimal 500 karakter")
	}
	if len(p.Media) > 20 {
		errs = append(errs, "carousel maksimal 20 media")
	}
	if utf8.RuneCountInString(s.Topic) > 50 || strings.ContainsAny(s.Topic, ".&") {
		errs = append(errs, "topik maksimal 50 karakter tanpa titik atau &")
	}
	for i, m := range p.Media {
		if m.IsVideo() && (m.Duration > 5*time.Minute || m.Size > 1<<30) {
			errs = append(errs, fmt.Sprintf("media %d: video maksimal 5 menit dan 1 GB", i+1))
		}
		if !m.IsVideo() && m.Size > 8<<20 {
			errs = append(errs, fmt.Sprintf("media %d: foto maksimal 8 MB", i+1))
		}
	}
	return errs
}

func (p *Threads) Step(ctx context.Context, j *Job) (Result, error) {
	s, err := settings[threadsSettings](j.Post)
	if err != nil {
		return Result{}, permanent("pengaturan tidak valid")
	}
	root, tok := p.Graph+"/v1.0/", j.Token.Access
	user := root + j.AccountID
	common := func(v url.Values) url.Values {
		if j.Post.Content != "" {
			v.Set("text", j.Post.Content)
		}
		if s.Topic != "" {
			v.Set("topic_tag", s.Topic)
		}
		setBool(v, "is_made_with_ai", s.AIGenerated)
		return v
	}
	f := containerFlow{
		createItem: func(ctx context.Context, i int, child bool) (string, error) {
			v := url.Values{"media_type": {"TEXT"}}
			if len(j.Post.Media) > 0 {
				if m := j.Post.Media[i]; m.IsVideo() {
					v = url.Values{"media_type": {"VIDEO"}, "video_url": {m.URL}}
				} else {
					v = url.Values{"media_type": {"IMAGE"}, "image_url": {m.URL}}
				}
			}
			if child {
				v.Set("is_carousel_item", "true")
			} else {
				common(v)
			}
			return metaPost(ctx, user+"/threads", tok, v)
		},
		createParent: func(ctx context.Context, ids []string) (string, error) {
			return metaPost(ctx, user+"/threads", tok, common(url.Values{"media_type": {"CAROUSEL"}, "children": {strings.Join(ids, ",")}}))
		},
		status: func(ctx context.Context, id string) (string, string, error) {
			var v struct {
				Status string `json:"status"`
				Error  string `json:"error_message"`
			}
			err := metaGet(ctx, root+id, tok, url.Values{"fields": {"status,error_message"}}, &v)
			return v.Status, v.Error, err
		},
		publish: func(ctx context.Context, id string) (string, error) {
			return metaPost(ctx, user+"/threads_publish", tok, url.Values{"creation_id": {id}})
		},
		permalink: func(ctx context.Context, id string) string { return permalink(ctx, root+id, tok) },
	}
	return f.step(ctx, j, max(1, len(j.Post.Media)))
}
