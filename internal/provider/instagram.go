package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Instagram memakai "Instagram API with Instagram Login" (akun Business/Creator).
type Instagram struct {
	ClientID, Secret, Redirect string
	AuthBase, APIBase, Graph   string
	Version                    string
}

func NewInstagram(id, secret, redirect, version string) *Instagram {
	return &Instagram{id, secret, redirect, "https://www.instagram.com", "https://api.instagram.com", "https://graph.instagram.com", version}
}

type instagramSettings struct {
	Type         string `json:"type"` // "post" | "story"
	AIGenerated  bool   `json:"ai_generated"`
	HideFromFeed bool   `json:"hide_from_feed"`
}

func (*Instagram) ID() string                   { return "instagram" }
func (*Instagram) Name() string                 { return "Instagram" }
func (*Instagram) RefreshBefore() time.Duration { return 30 * 24 * time.Hour }

const instagramScopes = "instagram_business_basic,instagram_business_content_publish"

func (p *Instagram) AuthURL(state string) string { return p.authURL(state, instagramScopes) }

func (p *Instagram) authURL(state string, scopes ...string) string {
	return p.AuthBase + "/oauth/authorize?" + url.Values{
		"client_id": {p.ClientID}, "redirect_uri": {p.Redirect}, "response_type": {"code"},
		"scope": {strings.Join(scopes, ",")}, "state": {state},
	}.Encode()
}

func (p *Instagram) Exchange(ctx context.Context, code string) (Token, error) {
	res, err := call(ctx, request{method: http.MethodPost, url: p.APIBase + "/oauth/access_token", form: url.Values{
		"client_id": {p.ClientID}, "client_secret": {p.Secret}, "grant_type": {"authorization_code"},
		"redirect_uri": {p.Redirect}, "code": {strings.TrimSuffix(code, "#_")},
	}}, nil)
	if err != nil {
		return Token{}, err
	}
	// Dokumentasi memakai {"data":[{...}]}, tetapi bentuk datar juga diterima.
	var short struct {
		metaToken
		Data []metaToken `json:"data"`
	}
	if err := res.decode(&short); err != nil {
		return Token{}, err
	}
	t := short.metaToken
	if len(short.Data) > 0 {
		t = short.Data[0]
	}
	if t.Access == "" {
		return Token{}, permanent("Instagram tidak mengembalikan token")
	}
	var long metaToken
	if err := metaGet(ctx, p.Graph+"/access_token", t.Access, url.Values{"grant_type": {"ig_exchange_token"}, "client_secret": {p.Secret}}, &long); err != nil {
		return Token{}, err
	}
	return Token{Access: long.Access, ExpiresAt: expiry(long.Expires), Subject: t.UserID.String(), Scopes: t.scopes()}, nil
}

func (p *Instagram) Refresh(ctx context.Context, t Token) (Token, error) {
	var v metaToken
	err := metaGet(ctx, p.Graph+"/refresh_access_token", t.Access, url.Values{"grant_type": {"ig_refresh_token"}}, &v)
	return Token{Access: v.Access, ExpiresAt: expiry(v.Expires)}, refreshFailed(err)
}

func (p *Instagram) Accounts(ctx context.Context, t Token) ([]Account, error) {
	var v struct {
		UserID   json.Number `json:"user_id"`
		Username string      `json:"username"`
		Name     string      `json:"name"`
		Picture  string      `json:"profile_picture_url"`
	}
	if err := metaGet(ctx, p.Graph+"/"+p.Version+"/me", t.Access, url.Values{"fields": {"user_id,username,name,profile_picture_url"}}, &v); err != nil {
		return nil, err
	}
	if v.Name == "" {
		v.Name = v.Username
	}
	return []Account{{v.UserID.String(), v.Name, v.Username, v.Picture}}, nil
}

func (*Instagram) Validate(p Post) (errs []string) {
	s, err := settings[instagramSettings](p)
	if err != nil {
		return []string{"pengaturan tidak valid"}
	}
	story := s.Type == "story"
	switch n := len(p.Media); {
	case n == 0:
		errs = append(errs, "wajib menyertakan foto atau video")
	case story && n > 1:
		errs = append(errs, "Story hanya boleh berisi satu media")
	case n > 20:
		errs = append(errs, "carousel maksimal 20 media")
	}
	if !story {
		if utf8.RuneCountInString(p.Content) > 2200 {
			errs = append(errs, "caption maksimal 2.200 karakter")
		}
		if strings.Count(p.Content, "#") > 30 {
			errs = append(errs, "maksimal 30 hashtag")
		}
	}
	for i, m := range p.Media {
		switch {
		case m.IsVideo():
			maxDur, maxSize := 15*time.Minute, int64(300<<20)
			if story {
				maxDur, maxSize = time.Minute, 100<<20
			}
			if m.Duration > 0 && (m.Duration < 3*time.Second || m.Duration > maxDur) {
				errs = append(errs, fmt.Sprintf("media %d: durasi video harus 3 detik sampai %d menit", i+1, int(maxDur.Minutes())))
			}
			if m.Size > maxSize {
				errs = append(errs, fmt.Sprintf("media %d: video maksimal %d MB", i+1, maxSize>>20))
			}
		default:
			if m.Size > 8<<20 {
				errs = append(errs, fmt.Sprintf("media %d: foto maksimal 8 MB", i+1))
			}
			if r := ratio(m); !story && r > 0 && (r < 0.795 || r > 1.92) {
				errs = append(errs, fmt.Sprintf("media %d: rasio foto harus antara 4:5 dan 1.91:1", i+1))
			}
		}
	}
	return errs
}

func ratio(m Media) float64 {
	if m.Height == 0 {
		return 0
	}
	return float64(m.Width) / float64(m.Height)
}

func (p *Instagram) Step(ctx context.Context, j *Job) (Result, error) {
	s, err := settings[instagramSettings](j.Post)
	if err != nil {
		return Result{}, permanent("pengaturan tidak valid")
	}
	root := p.Graph + "/" + p.Version + "/"
	user, tok := root+j.AccountID, j.Token.Access
	f := containerFlow{
		createItem: func(ctx context.Context, i int, child bool) (string, error) {
			m, v := j.Post.Media[i], url.Values{}
			if m.IsVideo() {
				v.Set("video_url", m.URL)
			} else {
				v.Set("image_url", m.URL)
			}
			switch {
			case child:
				v.Set("is_carousel_item", "true")
				if m.IsVideo() {
					v.Set("media_type", "VIDEO")
				}
			case s.Type == "story":
				v.Set("media_type", "STORIES")
			default:
				if m.IsVideo() {
					v.Set("media_type", "REELS")
					v.Set("share_to_feed", fmt.Sprint(!s.HideFromFeed))
				}
				v.Set("caption", j.Post.Content)
			}
			if !child {
				setBool(v, "is_ai_generated", s.AIGenerated)
			}
			return metaPost(ctx, user+"/media", tok, v)
		},
		createParent: func(ctx context.Context, ids []string) (string, error) {
			v := url.Values{"media_type": {"CAROUSEL"}, "children": {strings.Join(ids, ",")}, "caption": {j.Post.Content}}
			setBool(v, "is_ai_generated", s.AIGenerated)
			return metaPost(ctx, user+"/media", tok, v)
		},
		status: func(ctx context.Context, id string) (string, string, error) {
			var v struct {
				Code   string `json:"status_code"`
				Status string `json:"status"`
			}
			err := metaGet(ctx, root+id, tok, url.Values{"fields": {"status_code,status"}}, &v)
			return v.Code, v.Status, err
		},
		publish: func(ctx context.Context, id string) (string, error) {
			return metaPost(ctx, user+"/media_publish", tok, url.Values{"creation_id": {id}})
		},
		permalink: func(ctx context.Context, id string) string { return permalink(ctx, root+id, tok) },
	}
	return f.step(ctx, j, len(j.Post.Media))
}
