package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type YouTube struct {
	ClientID, Secret, Redirect string
	AuthURLBase, TokenURL, API string
	Analytics                  string
	ChunkSize                  int64 // kelipatan 256 KiB
}

func NewYouTube(id, secret, redirect string) *YouTube {
	return &YouTube{id, secret, redirect, "https://accounts.google.com/o/oauth2/v2/auth",
		"https://oauth2.googleapis.com/token", "https://youtube.googleapis.com", "https://youtubeanalytics.googleapis.com", 16 << 20}
}

type youtubeSettings struct {
	Title       string   `json:"title"`
	Privacy     string   `json:"privacy"`
	Tags        []string `json:"tags"`
	MadeForKids *bool    `json:"made_for_kids"`
	AIGenerated bool     `json:"ai_generated"`
}

func (*YouTube) ID() string                   { return "youtube" }
func (*YouTube) Name() string                 { return "YouTube" }
func (*YouTube) RefreshBefore() time.Duration { return 10 * time.Minute }

func (p *YouTube) AuthURL(state string) string { return p.authURL(state) }

func (p *YouTube) authURL(state string, extra ...string) string {
	scopes := append([]string{"https://www.googleapis.com/auth/youtube.upload", "https://www.googleapis.com/auth/youtube.readonly"}, extra...)
	return p.AuthURLBase + "?" + url.Values{
		"client_id": {p.ClientID}, "redirect_uri": {p.Redirect}, "response_type": {"code"},
		"scope":       {strings.Join(scopes, " ")},
		"access_type": {"offline"}, "prompt": {"consent"}, "state": {state},
	}.Encode()
}

type oauthToken struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int64  `json:"expires_in"`
	OpenID  string `json:"open_id"`
	Scope   string `json:"scope"` // dipisah spasi atau koma, tergantung platform
}

func (t oauthToken) token() Token {
	scopes := strings.FieldsFunc(t.Scope, func(r rune) bool { return r == ' ' || r == ',' })
	return Token{Access: t.Access, Refresh: t.Refresh, ExpiresAt: expiry(t.Expires), Subject: t.OpenID, Scopes: strings.Join(scopes, ",")}
}

func (p *YouTube) token(ctx context.Context, form url.Values) (Token, error) {
	form.Set("client_id", p.ClientID)
	form.Set("client_secret", p.Secret)
	var v oauthToken
	_, err := call(ctx, request{method: http.MethodPost, url: p.TokenURL, form: form}, &v)
	return v.token(), err
}

func (p *YouTube) Exchange(ctx context.Context, code string) (Token, error) {
	return p.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.Redirect}})
}

func (p *YouTube) Refresh(ctx context.Context, t Token) (Token, error) {
	n, err := p.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	return n, refreshFailed(err)
}

func (p *YouTube) Accounts(ctx context.Context, t Token) ([]Account, error) {
	var v struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title      string `json:"title"`
				CustomURL  string `json:"customUrl"`
				Thumbnails struct {
					Default struct {
						URL string `json:"url"`
					} `json:"default"`
				} `json:"thumbnails"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if _, err := call(ctx, request{method: http.MethodGet, url: p.API + "/youtube/v3/channels?part=snippet&mine=true", bearer: t.Access}, &v); err != nil {
		return nil, err
	}
	if len(v.Items) == 0 {
		return nil, permanent("Akun Google ini tidak punya channel YouTube")
	}
	var out []Account
	for _, c := range v.Items {
		out = append(out, Account{c.ID, c.Snippet.Title, strings.TrimPrefix(c.Snippet.CustomURL, "@"), c.Snippet.Thumbnails.Default.URL})
	}
	return out, nil
}

func (*YouTube) Validate(p Post) (errs []string) {
	s, err := settings[youtubeSettings](p)
	if err != nil {
		return []string{"pengaturan tidak valid"}
	}
	if len(p.Media) != 1 || !p.Media[0].IsVideo() {
		errs = append(errs, "wajib berisi tepat satu video")
	}
	if t := strings.TrimSpace(s.Title); t == "" || utf8.RuneCountInString(t) > 100 {
		errs = append(errs, "judul wajib diisi, maksimal 100 karakter")
	}
	if len(p.Content) > 5000 {
		errs = append(errs, "deskripsi maksimal 5.000 karakter")
	}
	if strings.ContainsAny(s.Title+p.Content, "<>") {
		errs = append(errs, "judul dan deskripsi tidak boleh memuat < atau >")
	}
	if len(strings.Join(s.Tags, ",")) > 500 {
		errs = append(errs, "total tag maksimal 500 karakter")
	}
	switch s.Privacy {
	case "public", "unlisted", "private":
	default:
		errs = append(errs, "pilih privasi video")
	}
	if s.MadeForKids == nil {
		errs = append(errs, "tentukan apakah video dibuat untuk anak-anak")
	}
	return errs
}

func (p *YouTube) Step(ctx context.Context, j *Job) (Result, error) {
	m := j.Post.Media[0]
	var offset int64
	if j.State["session"] == "" {
		if err := p.start(ctx, j, m); err != nil {
			return Result{}, err
		}
	} else {
		// Lanjutkan dari byte terakhir yang diterima YouTube.
		res, err := p.put(ctx, j, m, 0, 0)
		if err != nil {
			return Result{}, err
		}
		if res.status != http.StatusPermanentRedirect {
			return p.finished(j, res)
		}
		offset = nextOffset(res)
	}
	for offset < m.Size {
		n := min(p.ChunkSize, m.Size-offset)
		res, err := p.put(ctx, j, m, offset, n)
		if err != nil {
			return Result{}, err
		}
		if res.status != http.StatusPermanentRedirect {
			return p.finished(j, res)
		}
		next := nextOffset(res)
		if next <= offset {
			return Result{}, &Error{Kind: Transient, Msg: "YouTube tidak menerima potongan video"}
		}
		offset = next
	}
	return Result{Wait: 10 * time.Second}, nil
}

func (p *YouTube) start(ctx context.Context, j *Job, m Media) error {
	s, err := settings[youtubeSettings](j.Post)
	if err != nil {
		return permanent("pengaturan tidak valid")
	}
	status := map[string]any{"privacyStatus": s.Privacy, "containsSyntheticMedia": s.AIGenerated}
	if s.MadeForKids != nil {
		status["selfDeclaredMadeForKids"] = *s.MadeForKids
	}
	res, err := call(ctx, request{
		method: http.MethodPost, bearer: j.Token.Access,
		url: p.API + "/upload/youtube/v3/videos?uploadType=resumable&part=snippet,status",
		header: map[string]string{
			"X-Upload-Content-Length": strconv.FormatInt(m.Size, 10),
			"X-Upload-Content-Type":   m.MIME,
		},
		json: map[string]any{
			"snippet": map[string]any{"title": strings.TrimSpace(s.Title), "description": j.Post.Content, "tags": s.Tags},
			"status":  status,
		},
	}, nil)
	if err != nil {
		return err
	}
	loc := res.header.Get("Location")
	if loc == "" {
		return &Error{Kind: Transient, Msg: "YouTube tidak memberi sesi upload"}
	}
	j.State["session"] = loc
	return j.begin(ctx)
}

// put mengirim satu potongan; n == 0 hanya menanyakan progres.
func (p *YouTube) put(ctx context.Context, j *Job, m Media, off, n int64) (*response, error) {
	rq := request{method: http.MethodPut, url: j.State["session"], bearer: j.Token.Access}
	if n == 0 {
		rq.body, rq.header = http.NoBody, map[string]string{"Content-Range": fmt.Sprintf("bytes */%d", m.Size)}
	} else {
		f, err := section(m.Path, off, n)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		rq.body, rq.size = f, n
		rq.header = map[string]string{"Content-Type": m.MIME, "Content-Range": fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, m.Size)}
	}
	res, err := raw(ctx, rq)
	if err != nil {
		return nil, err
	}
	switch {
	case res.status == http.StatusPermanentRedirect, res.status == http.StatusOK, res.status == http.StatusCreated:
		return res, nil
	case res.status == http.StatusNotFound, res.status == http.StatusGone:
		// Sesi hangus. Tidak ada cara memastikan upload lama sempat selesai.
		return nil, errUnknownOutcome()
	}
	e := &Error{Kind: kindFromStatus(res.status), Status: res.status, Msg: errorMessage(res.body)}
	if e.Msg == "" {
		e.Msg = "upload ke YouTube gagal (HTTP " + strconv.Itoa(res.status) + ")"
	}
	return nil, e
}

func (p *YouTube) finished(j *Job, res *response) (Result, error) {
	var v struct {
		ID string `json:"id"`
	}
	if err := res.decode(&v); err != nil || v.ID == "" {
		return Result{}, errUnknownOutcome()
	}
	return Result{Done: true, ExternalID: v.ID, URL: "https://www.youtube.com/watch?v=" + v.ID}, nil
}

func nextOffset(res *response) int64 {
	_, last, ok := strings.Cut(res.header.Get("Range"), "-")
	if !ok {
		return 0
	}
	n, err := strconv.ParseInt(last, 10, 64)
	if err != nil {
		return 0
	}
	return n + 1
}
