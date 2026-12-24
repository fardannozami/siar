package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// containerFlow adalah alur bersama Instagram dan Threads:
// buat container -> tunggu diproses -> (induk carousel) -> terbitkan.
type containerFlow struct {
	createItem   func(ctx context.Context, i int, inCarousel bool) (string, error)
	createParent func(ctx context.Context, children []string) (string, error)
	status       func(ctx context.Context, id string) (status, detail string, err error)
	publish      func(ctx context.Context, id string) (string, error)
	permalink    func(ctx context.Context, id string) string
}

func (f containerFlow) step(ctx context.Context, j *Job, items int) (Result, error) {
	if id := j.State["container"]; id != "" {
		return f.finish(ctx, j, id)
	}
	if items == 1 {
		id, err := f.createItem(ctx, 0, false)
		if err != nil {
			return Result{}, err
		}
		j.State["container"] = id
		return Result{Wait: 5 * time.Second}, j.Save(ctx)
	}

	var children []string
	if s := j.State["children"]; s != "" {
		children = strings.Split(s, ",")
	}
	for i := len(children); i < items; i++ {
		id, err := f.createItem(ctx, i, true)
		if err != nil {
			return Result{}, err
		}
		children = append(children, id)
		j.State["children"] = strings.Join(children, ",")
		if err := j.Save(ctx); err != nil {
			return Result{}, err
		}
	}
	for _, id := range children {
		ready, _, err := f.ready(ctx, id)
		if err != nil {
			return Result{}, err
		}
		if !ready {
			return Result{Wait: 20 * time.Second}, nil
		}
	}
	id, err := f.createParent(ctx, children)
	if err != nil {
		return Result{}, err
	}
	j.State["container"] = id
	return Result{Wait: 5 * time.Second}, j.Save(ctx)
}

func (f containerFlow) finish(ctx context.Context, j *Job, container string) (Result, error) {
	// Status container adalah sumber kebenaran: bila publish sebelumnya terputus
	// tetapi berhasil, statusnya PUBLISHED sehingga tidak akan terbit dua kali.
	ready, published, err := f.ready(ctx, container)
	if err != nil {
		return Result{}, err
	}
	if published {
		return Result{Done: true}, nil
	}
	if !ready {
		return Result{Wait: 20 * time.Second}, nil
	}
	if err := j.begin(ctx); err != nil {
		return Result{}, err
	}
	id, err := f.publish(ctx, container)
	if err != nil {
		if KindOf(err) != Transient {
			j.rollback()
		}
		return Result{}, err
	}
	return Result{Done: true, ExternalID: id, URL: f.permalink(ctx, id)}, nil
}

func (f containerFlow) ready(ctx context.Context, id string) (ready, published bool, err error) {
	status, detail, err := f.status(ctx, id)
	if err != nil {
		return false, false, err
	}
	switch status {
	case "FINISHED":
		return true, false, nil
	case "PUBLISHED":
		return true, true, nil
	case "ERROR":
		return false, false, permanent("Platform gagal memproses media: %s", detail)
	case "EXPIRED":
		return false, false, permanent("Media kedaluwarsa di platform sebelum sempat diterbitkan")
	}
	return false, false, nil
}

// classifyMeta membaca kode error Graph API, yang hampir selalu berstatus 400.
func classifyMeta(status int, body []byte) *Error {
	var v struct {
		Error struct {
			Message     string `json:"message"`
			UserMsg     string `json:"error_user_msg"`
			Code        int    `json:"code"`
			Subcode     int    `json:"error_subcode"`
			IsTransient bool   `json:"is_transient"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &v) != nil || v.Error.Message == "" {
		return nil
	}
	e := &Error{Kind: kindFromStatus(status), Msg: truncate(v.Error.Message, 400)}
	if v.Error.UserMsg != "" {
		e.Msg = truncate(v.Error.UserMsg, 400)
	}
	switch v.Error.Code {
	case 190:
		e.Kind = Auth
	case 1, 2, 4, 17, 32, 613, 9007: // gangguan, rate limit, media belum siap
		e.Kind = Transient
	}
	if v.Error.IsTransient {
		e.Kind = Transient
	}
	return e
}

func metaGet(ctx context.Context, base, token string, q url.Values, out any) error {
	q.Set("access_token", token)
	_, err := call(ctx, request{method: http.MethodGet, url: base + "?" + q.Encode(), classify: classifyMeta}, out)
	return err
}

func metaPost(ctx context.Context, endpoint, token string, form url.Values) (string, error) {
	form.Set("access_token", token)
	var out struct {
		ID string `json:"id"`
	}
	_, err := call(ctx, request{method: http.MethodPost, url: endpoint, form: form, classify: classifyMeta}, &out)
	if err == nil && out.ID == "" {
		err = &Error{Kind: Transient, Msg: "platform tidak mengembalikan ID"}
	}
	return out.ID, err
}

type metaToken struct {
	Access  string      `json:"access_token"`
	UserID  json.Number `json:"user_id"` // bisa melebihi presisi float64
	Expires int64       `json:"expires_in"`
	// Dokumentasi menyebut daftar, contohnya string dipisah koma; terima keduanya.
	Permissions json.RawMessage `json:"permissions"`
}

func (t metaToken) scopes() string {
	var s string
	if json.Unmarshal(t.Permissions, &s) == nil {
		return strings.ReplaceAll(s, " ", "")
	}
	var l []string
	_ = json.Unmarshal(t.Permissions, &l)
	return strings.Join(l, ",")
}

func permalink(ctx context.Context, endpoint, token string) string {
	var v struct {
		Permalink string `json:"permalink"`
	}
	// Gagal mengambil tautan tidak membatalkan post yang sudah terbit.
	_ = metaGet(ctx, endpoint, token, url.Values{"fields": {"permalink"}}, &v)
	return v.Permalink
}

func setBool(f url.Values, k string, v bool) {
	if v {
		f.Set(k, strconv.FormatBool(v))
	}
}
