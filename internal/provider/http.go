package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Tanpa Timeout global karena dipakai juga untuk upload besar; panggilan API
// biasa dibatasi lewat context di call().
var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 3 * time.Minute,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
	},
	// Jangan pernah meneruskan token ke host lain; 308 milik YouTube juga bukan redirect.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

const apiTimeout = 90 * time.Second

type request struct {
	method string
	url    string
	header map[string]string
	bearer string
	json   any
	form   url.Values
	body   io.Reader
	size   int64
	// classify boleh menyempurnakan error dari body respons non-2xx.
	classify func(status int, body []byte) *Error
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r *response) decode(out any) error {
	if err := json.Unmarshal(r.body, out); err != nil {
		return &Error{Kind: Transient, Status: r.status, Msg: "respons platform tidak bisa dibaca", Err: err}
	}
	return nil
}

// raw mengirim request dan mengembalikan respons apa pun statusnya.
func raw(ctx context.Context, rq request) (*response, error) {
	body, ctype := rq.body, ""
	switch {
	case rq.json != nil:
		b, err := json.Marshal(rq.json)
		if err != nil {
			return nil, err
		}
		body, rq.size, ctype = bytes.NewReader(b), int64(len(b)), "application/json; charset=UTF-8"
	case rq.form != nil:
		s := rq.form.Encode()
		body, rq.size, ctype = strings.NewReader(s), int64(len(s)), "application/x-www-form-urlencoded"
	}
	req, err := http.NewRequestWithContext(ctx, rq.method, rq.url, body)
	if err != nil {
		return nil, errors.New("URL platform tidak valid")
	}
	if body != nil {
		req.ContentLength = rq.size
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if rq.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+rq.bearer)
	}
	for k, v := range rq.header {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		// url.Error memuat URL lengkap, termasuk access_token di query. Buang.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return &response{res.StatusCode, res.Header, b}, nil
}

// call mengirim request API dan mengubah status non-2xx menjadi *Error.
func call(ctx context.Context, rq request, out any) (*response, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	return send(ctx, rq, out)
}

func send(ctx context.Context, rq request, out any) (*response, error) {
	res, err := raw(ctx, rq)
	if err != nil {
		return nil, err
	}
	if res.status < 200 || res.status > 299 {
		var e *Error
		if rq.classify != nil {
			e = rq.classify(res.status, res.body)
		}
		if e == nil {
			e = &Error{Kind: kindFromStatus(res.status), Msg: errorMessage(res.body)}
		}
		e.Status = res.status
		if e.Msg == "" {
			e.Msg = "platform membalas " + http.StatusText(res.status)
		}
		return res, e
	}
	if out != nil {
		return res, res.decode(out)
	}
	return res, nil
}

// errorMessage mengambil pesan dari bentuk error umum (Google, LinkedIn, OAuth).
func errorMessage(body []byte) string {
	var v struct {
		Message string          `json:"message"`
		Desc    string          `json:"error_description"`
		Error   json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	var nested struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(v.Error, &nested)
	var plain string
	_ = json.Unmarshal(v.Error, &plain)
	for _, s := range []string{nested.Message, v.Message, v.Desc, plain} {
		if s != "" {
			return truncate(s, 400)
		}
	}
	return ""
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// section membuka potongan [off, off+n) dari sebuah file.
func section(path string, off, n int64) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, permanent("file media tidak ditemukan di server")
	}
	return struct {
		io.Reader
		io.Closer
	}{io.NewSectionReader(f, off, n), f}, nil
}

// refreshFailed: penolakan refresh token berarti akun harus dihubungkan ulang.
func refreshFailed(err error) error {
	if e, ok := errors.AsType[*Error](err); ok && e.Kind == Permanent {
		e.Kind = Auth
	}
	return err
}

func expiry(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Now().Add(time.Duration(seconds) * time.Second)
}
