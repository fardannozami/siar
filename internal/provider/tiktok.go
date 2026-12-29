package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type TikTok struct {
	ClientKey, Secret, Redirect string
	AuthBase, API               string
}

func NewTikTok(key, secret, redirect string) *TikTok {
	return &TikTok{key, secret, redirect, "https://www.tiktok.com", "https://open.tiktokapis.com"}
}

type tiktokSettings struct {
	Title           string `json:"title"` // khusus foto
	Privacy         string `json:"privacy"`
	AllowComment    bool   `json:"allow_comment"`
	AllowDuet       bool   `json:"allow_duet"`
	AllowStitch     bool   `json:"allow_stitch"`
	YourBrand       bool   `json:"your_brand"`
	BrandedContent  bool   `json:"branded_content"`
	AIGenerated     bool   `json:"ai_generated"`
	AutoMusic       bool   `json:"auto_music"`
	ConsentAccepted bool   `json:"consent"`
}

// CreatorInfo wajib ditampilkan di composer menurut Content Sharing Guidelines.
type CreatorInfo struct {
	Nickname        string   `json:"creator_nickname"`
	Username        string   `json:"creator_username"`
	PrivacyOptions  []string `json:"privacy_level_options"`
	CommentDisabled bool     `json:"comment_disabled"`
	DuetDisabled    bool     `json:"duet_disabled"`
	StitchDisabled  bool     `json:"stitch_disabled"`
	MaxDurationSec  int      `json:"max_video_post_duration_sec"`
}

func (*TikTok) ID() string                   { return "tiktok" }
func (*TikTok) Name() string                 { return "TikTok" }
func (*TikTok) RefreshBefore() time.Duration { return 10 * time.Minute }

func (p *TikTok) AuthURL(state string) string { return p.authURL(state) }

func (p *TikTok) authURL(state string, extra ...string) string {
	return p.AuthBase + "/v2/auth/authorize/?" + url.Values{
		"client_key": {p.ClientKey}, "redirect_uri": {p.Redirect}, "response_type": {"code"},
		"disable_auto_auth": {"1"}, // tanpa ini halaman izin dilewati bila pengguna pernah menyetujui
		"scope":             {strings.Join(append([]string{"user.info.basic", "video.publish"}, extra...), ",")}, "state": {state},
	}.Encode()
}

func (p *TikTok) token(ctx context.Context, form url.Values) (Token, error) {
	form.Set("client_key", p.ClientKey)
	form.Set("client_secret", p.Secret)
	var v oauthToken
	res, err := call(ctx, request{method: http.MethodPost, url: p.API + "/v2/oauth/token/", form: form}, &v)
	if err == nil && v.Access == "" { // TikTok bisa membalas 200 berisi error
		err = &Error{Kind: Permanent, Status: res.status, Msg: errorMessage(res.body)}
	}
	return v.token(), err
}

func (p *TikTok) Exchange(ctx context.Context, code string) (Token, error) {
	return p.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.Redirect}})
}

func (p *TikTok) Refresh(ctx context.Context, t Token) (Token, error) {
	n, err := p.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	return n, refreshFailed(err)
}

// Revoke mencabut izin Siar di akun TikTok pengguna.
func (p *TikTok) Revoke(ctx context.Context, t Token) error {
	form := url.Values{"client_key": {p.ClientKey}, "client_secret": {p.Secret}, "token": {t.Access}}
	res, err := call(ctx, request{method: http.MethodPost, url: p.API + "/v2/oauth/revoke/", form: form}, nil)
	if err != nil {
		return err
	}
	var v struct{ Error string }
	if json.Unmarshal(res.body, &v) == nil && v.Error != "" { // bisa dibalas 200; sukses berisi {} atau kosong
		return &Error{Kind: Permanent, Status: res.status, Msg: errorMessage(res.body)}
	}
	return nil
}

// api menangani amplop {data, error}; error.code bisa terisi walau HTTP 200.
func (p *TikTok) api(ctx context.Context, method, path, token string, body, out any) error {
	res, err := call(ctx, request{method: method, url: p.API + path, bearer: token, json: body, classify: classifyTikTok}, nil)
	if err != nil {
		return err
	}
	if e := classifyTikTok(res.status, res.body); e != nil {
		e.Status = http.StatusBadRequest // ditolak eksplisit
		return e
	}
	return res.decode(&struct {
		Data any `json:"data"`
	}{out})
}

func classifyTikTok(status int, body []byte) *Error {
	var v struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &v) != nil || v.Error.Code == "" || v.Error.Code == "ok" {
		return nil
	}
	e := &Error{Kind: Permanent, Msg: v.Error.Code + ": " + truncate(v.Error.Message, 300)}
	switch v.Error.Code {
	case "access_token_invalid", "scope_not_authorized":
		e.Kind = Auth
	case "rate_limit_exceeded", "internal_error":
		e.Kind = Transient
	case "unaudited_client_can_only_post_to_private_accounts":
		e.Msg = "Aplikasi TikTok Anda belum lolos audit: akun harus privat dan privasi post harus 'Hanya saya'."
	case "url_ownership_unverified":
		e.Msg = "Domain PUBLIC_URL belum diverifikasi di TikTok Developer Portal (URL properties)."
	default:
		if status >= 500 {
			e.Kind = Transient
		}
	}
	return e
}

func (p *TikTok) Accounts(ctx context.Context, t Token) ([]Account, error) {
	var v struct {
		User struct {
			OpenID string `json:"open_id"`
			Avatar string `json:"avatar_url"`
			Name   string `json:"display_name"`
		} `json:"user"`
	}
	if err := p.api(ctx, http.MethodGet, "/v2/user/info/?fields=open_id,avatar_url,display_name", t.Access, nil, &v); err != nil {
		return nil, err
	}
	return []Account{{v.User.OpenID, v.User.Name, "", v.User.Avatar}}, nil
}

func (p *TikTok) CreatorInfo(ctx context.Context, token string) (CreatorInfo, error) {
	var v CreatorInfo
	err := p.api(ctx, http.MethodPost, "/v2/post/publish/creator_info/query/", token, struct{}{}, &v)
	return v, err
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func (*TikTok) Validate(p Post) (errs []string) {
	s, err := settings[tiktokSettings](p)
	if err != nil {
		return []string{"pengaturan tidak valid"}
	}
	videos := 0
	for _, m := range p.Media {
		if m.IsVideo() {
			videos++
		}
	}
	switch {
	case len(p.Media) == 0:
		errs = append(errs, "wajib menyertakan video atau foto")
	case videos > 0 && len(p.Media) > 1:
		errs = append(errs, "isi satu video saja, atau beberapa foto tanpa video")
	case len(p.Media) > 35:
		errs = append(errs, "maksimal 35 foto")
	}
	if videos > 0 && utf16Len(p.Content) > 2200 {
		errs = append(errs, "caption maksimal 2.200 karakter")
	}
	if videos == 0 && (utf16Len(p.Content) > 4000 || utf16Len(s.Title) > 90) {
		errs = append(errs, "judul foto maksimal 90 dan deskripsi maksimal 4.000 karakter")
	}
	if s.Privacy == "" {
		errs = append(errs, "pilih siapa yang bisa melihat post")
	}
	if s.BrandedContent && s.Privacy == "SELF_ONLY" {
		errs = append(errs, "konten bermerek tidak boleh privat")
	}
	if !s.ConsentAccepted {
		errs = append(errs, "setujui Music Usage Confirmation TikTok")
	}
	return errs
}

func (p *TikTok) Step(ctx context.Context, j *Job) (Result, error) {
	if j.State["publish_id"] != "" {
		return p.poll(ctx, j)
	}
	if j.Committing() { // init foto terkirim, tetapi jawabannya tidak pernah tersimpan
		return Result{}, errUnknownOutcome()
	}
	s, err := settings[tiktokSettings](j.Post)
	if err != nil {
		return Result{}, permanent("pengaturan tidak valid")
	}
	info, err := p.CreatorInfo(ctx, j.Token.Access)
	if err != nil {
		return Result{}, err
	}
	if !slices.Contains(info.PrivacyOptions, s.Privacy) {
		return Result{}, permanent("Privasi %s tidak tersedia untuk akun ini", s.Privacy)
	}
	post := map[string]any{
		"privacy_level": s.Privacy, "disable_comment": !s.AllowComment || info.CommentDisabled,
		"brand_content_toggle": s.BrandedContent, "brand_organic_toggle": s.YourBrand,
	}
	if j.Post.Media[0].IsVideo() {
		return p.video(ctx, j, s, info, post)
	}
	return p.photos(ctx, j, s, post)
}

func (p *TikTok) video(ctx context.Context, j *Job, s tiktokSettings, info CreatorInfo, post map[string]any) (Result, error) {
	m := j.Post.Media[0]
	if info.MaxDurationSec > 0 && m.Duration > time.Duration(info.MaxDurationSec)*time.Second {
		return Result{}, permanent("Akun ini hanya boleh mengunggah video sampai %d detik", info.MaxDurationSec)
	}
	post["title"] = j.Post.Content
	post["disable_duet"] = !s.AllowDuet || info.DuetDisabled
	post["disable_stitch"] = !s.AllowStitch || info.StitchDisabled
	post["is_aigc"] = s.AIGenerated

	chunk, count := tiktokChunks(m.Size)
	var v struct {
		PublishID string `json:"publish_id"`
		UploadURL string `json:"upload_url"`
	}
	// Init saja belum menerbitkan apa pun; konten baru terkirim lewat PUT.
	if err := p.api(ctx, http.MethodPost, "/v2/post/publish/video/init/", j.Token.Access, map[string]any{
		"post_info":   post,
		"source_info": map[string]any{"source": "FILE_UPLOAD", "video_size": m.Size, "chunk_size": chunk, "total_chunk_count": count},
	}, &v); err != nil {
		return Result{}, err
	}
	if v.PublishID == "" || v.UploadURL == "" {
		return Result{}, &Error{Kind: Transient, Msg: "TikTok tidak memberi sesi upload"}
	}
	j.State["publish_id"] = v.PublishID
	if err := j.begin(ctx); err != nil {
		return Result{}, err
	}
	for i := range count {
		off, n := i*chunk, chunk
		if i == count-1 {
			n = m.Size - off // potongan terakhir menampung sisa byte
		}
		if err := p.upload(ctx, v.UploadURL, m, off, n); err != nil {
			return Result{}, err
		}
	}
	return Result{Wait: 15 * time.Second}, nil
}

func (p *TikTok) upload(ctx context.Context, target string, m Media, off, n int64) error {
	f, err := section(m.Path, off, n)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = send(ctx, request{method: http.MethodPut, url: target, body: f, size: n, header: map[string]string{
		"Content-Type": m.MIME, "Content-Range": fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, m.Size),
	}, classify: func(int, []byte) *Error {
		// Langkah berikutnya memeriksa status lalu mengulang dari awal bila perlu.
		return &Error{Kind: Transient, Msg: "upload video ke TikTok terputus"}
	}}, nil)
	return err
}

// tiktokChunks: potongan 5–64 MB, jumlah dibulatkan ke bawah.
func tiktokChunks(size int64) (chunk, count int64) {
	const single, part = 64_000_000, 32_000_000
	if size <= single {
		return size, 1
	}
	return part, size / part
}

func (p *TikTok) photos(ctx context.Context, j *Job, s tiktokSettings, post map[string]any) (Result, error) {
	urls := make([]string, len(j.Post.Media))
	for i, m := range j.Post.Media {
		urls[i] = m.URL
	}
	post["title"], post["description"], post["auto_add_music"] = s.Title, j.Post.Content, s.AutoMusic
	var v struct {
		PublishID string `json:"publish_id"`
	}
	if err := j.begin(ctx); err != nil {
		return Result{}, err
	}
	if err := p.api(ctx, http.MethodPost, "/v2/post/publish/content/init/", j.Token.Access, map[string]any{
		"media_type": "PHOTO", "post_mode": "DIRECT_POST", "post_info": post, "is_aigc": s.AIGenerated,
		"source_info": map[string]any{"source": "PULL_FROM_URL", "photo_images": urls, "photo_cover_index": 0},
	}, &v); err != nil {
		return Result{}, j.commitFailed(err)
	}
	if v.PublishID == "" {
		return Result{}, errUnknownOutcome()
	}
	j.State["publish_id"] = v.PublishID
	return Result{Wait: 15 * time.Second}, j.Save(ctx)
}

func (p *TikTok) poll(ctx context.Context, j *Job) (Result, error) {
	var v struct {
		Status   string        `json:"status"`
		Reason   string        `json:"fail_reason"`
		PostIDs  []json.Number `json:"publicaly_available_post_id"` // ejaan dari TikTok
		Uploaded int64         `json:"uploaded_bytes"`
	}
	if err := p.api(ctx, http.MethodPost, "/v2/post/publish/status/fetch/", j.Token.Access,
		map[string]string{"publish_id": j.State["publish_id"]}, &v); err != nil {
		return Result{}, err
	}
	switch v.Status {
	case "PUBLISH_COMPLETE":
		r := Result{Done: true, ExternalID: j.State["publish_id"]}
		if len(v.PostIDs) > 0 {
			r.ExternalID = v.PostIDs[0].String()
		}
		return r, nil
	case "FAILED":
		return Result{}, permanent("TikTok menolak post: %s", v.Reason)
	case "PROCESSING_UPLOAD":
		if m := j.Post.Media[0]; v.Uploaded < m.Size {
			// Upload belum lengkap berarti belum terbit, jadi aman memulai ulang.
			delete(j.State, "publish_id")
			j.rollback()
			return Result{}, &Error{Kind: Transient, Msg: "upload ke TikTok baru " + strconv.FormatInt(v.Uploaded, 10) + " byte; diulang"}
		}
	}
	return Result{Wait: 20 * time.Second}, nil
}
