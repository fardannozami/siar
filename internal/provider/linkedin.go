package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type LinkedIn struct {
	ClientID, Secret, Redirect string
	AuthBase, API              string
	Version                    string
	Pages                      bool // butuh akses Community Management API
}

func NewLinkedIn(id, secret, redirect, version string, pages bool) *LinkedIn {
	return &LinkedIn{id, secret, redirect, "https://www.linkedin.com", "https://api.linkedin.com", version, pages}
}

type linkedinSettings struct {
	Visibility string `json:"visibility"` // PUBLIC | CONNECTIONS
}

func (*LinkedIn) ID() string                   { return "linkedin" }
func (*LinkedIn) Name() string                 { return "LinkedIn" }
func (*LinkedIn) RefreshBefore() time.Duration { return 3 * 24 * time.Hour }

func (p *LinkedIn) AuthURL(state string) string { return p.authURL(state) }

func (p *LinkedIn) authURL(state string, pageScopes ...string) string {
	scope := "openid profile w_member_social"
	if p.Pages {
		scope += " " + strings.Join(append([]string{"r_organization_admin", "w_organization_social"}, pageScopes...), " ")
	}
	return p.AuthBase + "/oauth/v2/authorization?" + url.Values{
		"client_id": {p.ClientID}, "redirect_uri": {p.Redirect}, "response_type": {"code"}, "scope": {scope}, "state": {state},
	}.Encode()
}

func (p *LinkedIn) token(ctx context.Context, form url.Values) (Token, error) {
	form.Set("client_id", p.ClientID)
	form.Set("client_secret", p.Secret)
	var v oauthToken
	_, err := call(ctx, request{method: http.MethodPost, url: p.AuthBase + "/oauth/v2/accessToken", form: form}, &v)
	return v.token(), err
}

func (p *LinkedIn) Exchange(ctx context.Context, code string) (Token, error) {
	return p.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.Redirect}})
}

func (p *LinkedIn) Refresh(ctx context.Context, t Token) (Token, error) {
	n, err := p.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	return n, refreshFailed(err)
}

func (p *LinkedIn) rest(ctx context.Context, method, path, token string, body, out any) (*response, error) {
	return call(ctx, request{method: method, url: p.API + "/rest/" + path, bearer: token, json: body, header: map[string]string{
		"Linkedin-Version": p.Version, "X-Restli-Protocol-Version": "2.0.0",
	}}, out)
}

func (p *LinkedIn) Accounts(ctx context.Context, t Token) ([]Account, error) {
	var me struct {
		Sub     string `json:"sub"`
		Name    string `json:"name"`
		Picture string `json:"picture"`
	}
	if _, err := call(ctx, request{method: http.MethodGet, url: p.API + "/v2/userinfo", bearer: t.Access}, &me); err != nil {
		return nil, err
	}
	out := []Account{{"urn:li:person:" + me.Sub, me.Name, "", me.Picture}}
	if !p.Pages {
		return out, nil
	}
	var acls struct {
		Elements []struct {
			Organization string `json:"organization"`
			Target       string `json:"organizationTarget"`
		} `json:"elements"`
	}
	if _, err := p.rest(ctx, http.MethodGet, "organizationAcls?q=roleAssignee&role=ADMINISTRATOR&state=APPROVED&count=100", t.Access, nil, &acls); err != nil {
		return nil, err
	}
	for _, e := range acls.Elements {
		urn := e.Organization
		if urn == "" {
			urn = e.Target
		}
		id := strings.TrimPrefix(urn, "urn:li:organization:")
		if id == urn {
			continue
		}
		var org struct {
			Name   string `json:"localizedName"`
			Vanity string `json:"vanityName"`
		}
		if _, err := p.rest(ctx, http.MethodGet, "organizations/"+url.PathEscape(id), t.Access, nil, &org); err != nil {
			return nil, err
		}
		out = append(out, Account{urn, org.Name + " (Halaman)", org.Vanity, ""})
	}
	return out, nil
}

func (*LinkedIn) Validate(p Post) (errs []string) {
	s, err := settings[linkedinSettings](p)
	if err != nil {
		return []string{"pengaturan tidak valid"}
	}
	if s.Visibility != "" && s.Visibility != "PUBLIC" && s.Visibility != "CONNECTIONS" {
		errs = append(errs, "visibilitas tidak valid")
	}
	if strings.TrimSpace(p.Content) == "" && len(p.Media) == 0 {
		errs = append(errs, "isi teks atau media")
	}
	if utf8.RuneCountInString(p.Content) > 3000 {
		errs = append(errs, "teks maksimal 3.000 karakter")
	}
	if len(p.Media) > 20 {
		errs = append(errs, "maksimal 20 foto")
	}
	for i, m := range p.Media {
		if !m.IsVideo() {
			continue
		}
		if len(p.Media) > 1 {
			errs = append(errs, "video tidak bisa digabung dengan media lain")
			break
		}
		if m.MIME != "video/mp4" {
			errs = append(errs, "video harus MP4")
		}
		if m.Size < 75<<10 || m.Size > 500<<20 {
			errs = append(errs, "ukuran video harus 75 KB sampai 500 MB")
		}
		if m.Duration > 0 && (m.Duration < 3*time.Second || m.Duration > 30*time.Minute) {
			errs = append(errs, fmt.Sprintf("media %d: durasi video harus 3 detik sampai 30 menit", i+1))
		}
	}
	return errs
}

// escapeLittle meng-escape karakter khusus "little text", tetapi membiarkan
// tanda # yang memulai hashtag.
func escapeLittle(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		hashtag := r == '#' && i+1 < len(rs) && (unicode.IsLetter(rs[i+1]) || unicode.IsDigit(rs[i+1]))
		if strings.ContainsRune(`\|{}@[]()<>#*_~`, r) && !hashtag {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (p *LinkedIn) Step(ctx context.Context, j *Job) (Result, error) {
	if j.Committing() { // LinkedIn tidak punya cara mencocokkan post yang terputus
		return Result{}, errUnknownOutcome()
	}
	var urns []string
	if s := j.State["assets"]; s != "" {
		urns = strings.Split(s, ",")
	}
	if len(urns) < len(j.Post.Media) {
		for _, m := range j.Post.Media[len(urns):] {
			upload := p.uploadImage
			if m.IsVideo() {
				upload = p.uploadVideo
			}
			urn, err := upload(ctx, j, m)
			if err != nil {
				return Result{}, err
			}
			urns = append(urns, urn)
			j.State["assets"] = strings.Join(urns, ",")
			if err := j.Save(ctx); err != nil {
				return Result{}, err
			}
		}
		return Result{Wait: 15 * time.Second}, nil
	}
	for _, urn := range urns {
		ready, err := p.assetReady(ctx, j, urn)
		if err != nil {
			return Result{}, err
		}
		if !ready {
			return Result{Wait: 15 * time.Second}, nil
		}
	}

	s, err := settings[linkedinSettings](j.Post)
	if err != nil {
		return Result{}, permanent("pengaturan tidak valid")
	}
	if s.Visibility == "" || strings.HasPrefix(j.AccountID, "urn:li:organization:") {
		s.Visibility = "PUBLIC"
	}
	body := map[string]any{
		"author": j.AccountID, "commentary": escapeLittle(j.Post.Content), "visibility": s.Visibility,
		"distribution":   map[string]any{"feedDistribution": "MAIN_FEED", "targetEntities": []any{}, "thirdPartyDistributionChannels": []any{}},
		"lifecycleState": "PUBLISHED", "isReshareDisabledByAuthor": false,
	}
	switch len(urns) {
	case 0:
	case 1:
		body["content"] = map[string]any{"media": map[string]string{"id": urns[0]}}
	default:
		images := make([]map[string]string, len(urns))
		for i, u := range urns {
			images[i] = map[string]string{"id": u}
		}
		body["content"] = map[string]any{"multiImage": map[string]any{"images": images}}
	}
	if err := j.begin(ctx); err != nil {
		return Result{}, err
	}
	res, err := p.rest(ctx, http.MethodPost, "posts", j.Token.Access, body, nil)
	if err != nil {
		return Result{}, j.commitFailed(err)
	}
	r := Result{Done: true, ExternalID: res.header.Get("x-restli-id")}
	if r.ExternalID != "" {
		r.URL = "https://www.linkedin.com/feed/update/" + r.ExternalID
	}
	return r, nil
}

func (p *LinkedIn) assetReady(ctx context.Context, j *Job, urn string) (bool, error) {
	kind := "images/"
	if strings.HasPrefix(urn, "urn:li:video:") {
		kind = "videos/"
	}
	var v struct {
		Status string `json:"status"`
		Reason string `json:"processingFailureReason"`
	}
	_, err := p.rest(ctx, http.MethodGet, kind+url.QueryEscape(urn), j.Token.Access, nil, &v)
	if e, ok := errors.AsType[*Error](err); ok && e.Status == http.StatusForbidden {
		// w_member_social tidak boleh membaca status aset; jeda setelah upload jadi gantinya.
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if v.Status == "PROCESSING_FAILED" {
		return false, permanent("LinkedIn gagal memproses media: %s", v.Reason)
	}
	return v.Status == "AVAILABLE", nil
}

func (p *LinkedIn) uploadImage(ctx context.Context, j *Job, m Media) (string, error) {
	var v struct {
		Value struct {
			UploadURL string `json:"uploadUrl"`
			Image     string `json:"image"`
		} `json:"value"`
	}
	if _, err := p.rest(ctx, http.MethodPost, "images?action=initializeUpload", j.Token.Access,
		map[string]any{"initializeUploadRequest": map[string]string{"owner": j.AccountID}}, &v); err != nil {
		return "", err
	}
	_, err := putSection(ctx, v.Value.UploadURL, j.Token.Access, m, 0, m.Size)
	return v.Value.Image, err
}

func (p *LinkedIn) uploadVideo(ctx context.Context, j *Job, m Media) (string, error) {
	var v struct {
		Value struct {
			Video        string `json:"video"`
			Token        string `json:"uploadToken"`
			Instructions []struct {
				First int64  `json:"firstByte"`
				Last  int64  `json:"lastByte"`
				URL   string `json:"uploadUrl"`
			} `json:"uploadInstructions"`
		} `json:"value"`
	}
	if _, err := p.rest(ctx, http.MethodPost, "videos?action=initializeUpload", j.Token.Access, map[string]any{
		"initializeUploadRequest": map[string]any{"owner": j.AccountID, "fileSizeBytes": m.Size, "uploadCaptions": false, "uploadThumbnail": false},
	}, &v); err != nil {
		return "", err
	}
	var etags []string
	for _, in := range v.Value.Instructions {
		res, err := putSection(ctx, in.URL, "", m, in.First, in.Last-in.First+1)
		if err != nil {
			return "", err
		}
		etags = append(etags, res.header.Get("ETag"))
	}
	_, err := p.rest(ctx, http.MethodPost, "videos?action=finalizeUpload", j.Token.Access, map[string]any{
		"finalizeUploadRequest": map[string]any{"video": v.Value.Video, "uploadToken": v.Value.Token, "uploadedPartIds": etags},
	}, nil)
	return v.Value.Video, err
}

func putSection(ctx context.Context, target, bearer string, m Media, off, n int64) (*response, error) {
	f, err := section(m.Path, off, n)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return send(ctx, request{method: http.MethodPut, url: target, bearer: bearer, body: f, size: n, header: map[string]string{
		"Content-Type": "application/octet-stream", "Content-Length": strconv.FormatInt(n, 10),
	}}, nil)
}
