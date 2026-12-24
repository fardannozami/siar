package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Provider adalah layanan AI yang bisa dipilih pengguna. Selain Claude, semuanya
// dipanggil lewat Chat Completions yang formatnya sama.
type Provider struct {
	ID, base string
	prefer   []string // model bawaan, yang pertama tersedia dipakai
}

var providers = []Provider{
	{"gemini", "https://generativelanguage.googleapis.com/v1beta/openai", []string{"gemini-3.8-flash", "gemini-3.6-flash", "gemini-3.5-flash-lite"}},
	{"groq", "https://api.groq.com/openai/v1", []string{"openai/gpt-oss-120b", "llama-3.3-70b-versatile"}},
	{"openrouter", "https://openrouter.ai/api/v1", []string{"google/gemma-4-31b-it:free", "openrouter/free"}},
	{"mistral", "https://api.mistral.ai/v1", []string{"mistral-small-latest"}},
	{"claude", "", []string{"claude-opus-5-6"}},
	{"openai", "https://api.openai.com/v1", nil},
	{"other", "", nil},
}

func find(id string) (Provider, bool) {
	i := slices.IndexFunc(providers, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return providers[i], true
}

// Default memilih model bawaan dari yang tersedia; kosong berarti pengguna harus memilih.
func Default(provider string, ms []Model) string {
	p, _ := find(provider)
	for _, want := range p.prefer {
		if slices.ContainsFunc(ms, func(m Model) bool { return m.ID == want }) {
			return want
		}
	}
	if len(ms) == 1 {
		return ms[0].ID
	}
	return ""
}

// checkURL memeriksa alamat layanan buatan pengguna sendiri.
func checkURL(raw string, local bool) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", &Error{Msg: "Alamat API harus lengkap dan memakai https, mis. https://contoh.com/v1"}
	}
	return u.String(), nil
}

// internal melengkapi pemeriksaan bawaan: CGNAT, serta alamat IPv6 yang membungkus IPv4 (NAT64 dan 6to4).
var internal = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16")}

var errPrivate = errors.New("alamat jaringan internal")

// newHTTP menolak alamat internal supaya kolom alamat API tidak bisa dipakai
// menjelajahi jaringan server, dan tidak mengikuti pengalihan yang membawa kunci.
func newHTTP(local bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !local {
		d.Control = func(_, addr string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(addr)
			if err != nil {
				return err
			}
			ip := ap.Addr().Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || slices.ContainsFunc(internal, func(p netip.Prefix) bool { return p.Contains(ip) }) {
				return errPrivate
			}
			return nil
		}
	}
	return &http.Client{
		Transport:     &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func isFree(model string) bool {
	return strings.HasSuffix(model, ":free") || model == "openrouter/free"
}

func unreachable(ctx context.Context, msg string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{"Model AI ini tidak menjawab tepat waktu. Coba lagi nanti atau pilih model lain.", http.StatusGatewayTimeout}
	}
	return &Error{Msg: msg}
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, errPrivate) {
			return &Error{Msg: "Alamat API menunjuk ke jaringan internal server. Pemilik server bisa mengizinkannya dengan AI_ALLOW_LOCAL=true."}
		}
		return unreachable(ctx, "Tidak bisa terhubung ke layanan AI")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return unreachable(ctx, "Koneksi ke layanan AI terputus")
	}
	if res.StatusCode != http.StatusOK {
		return failure(res.StatusCode, reason(b))
	}
	if json.Unmarshal(b, out) != nil {
		return &Error{Msg: "Jawaban layanan AI tidak bisa dibaca; periksa alamat API-nya"}
	}
	return nil
}

// reason mengambil pesan galat; Gemini kadang membungkusnya dalam array.
func reason(b []byte) string {
	type body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	var v body
	if json.Unmarshal(b, &v) != nil {
		var vs []body
		if json.Unmarshal(b, &vs) != nil || len(vs) == 0 {
			return ""
		}
		v = vs[0]
	}
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(v.Error, &e) == nil && e.Message != "" {
		return e.Message
	}
	return v.Message
}

func (c *Client) chat(ctx context.Context, model, system, user string, schema map[string]any) (string, bool, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	in := map[string]any{"model": model, "response_format": map[string]string{"type": "json_object"}, "messages": []msg{
		{"system", system + "\n\nJawab hanya dengan satu objek JSON sesuai JSON Schema ini, tanpa teks lain:\n" + encode(schema)}, {"user", user}}}
	var out struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	err := c.call(ctx, http.MethodPost, "/chat/completions", in, &out)
	if e, ok := errors.AsType[*Error](err); ok && e.status == http.StatusBadRequest { // tidak semua model mengenal response_format
		delete(in, "response_format")
		err = c.call(ctx, http.MethodPost, "/chat/completions", in, &out)
	}
	if err != nil {
		return "", false, err
	}
	if len(out.Choices) == 0 {
		return "", false, &Error{Msg: "Layanan AI tidak memberi jawaban"}
	}
	ch := out.Choices[0]
	if ch.Finish == "content_filter" || ch.Message.Refusal != "" {
		return "", true, nil
	}
	text := ch.Message.Content
	if _, after, ok := strings.Cut(text, "</think>"); ok { // sebagian model terbuka menulis pikirannya
		text = after
	}
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j < i {
		return "", false, &Error{Msg: "Jawaban AI tidak bisa dibaca; coba model lain"}
	}
	return text[i : j+1], false, nil
}

// Model yang bisa dipilih. Free hanya diketahui untuk OpenRouter.
type Model struct {
	ID   string `json:"id"`
	Free bool   `json:"free"`
}

// Models memeriksa kunci sekaligus mengambil daftar model untuk menulis teks.
func (c *Client) Models(ctx context.Context) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var ids []string
	if c.provider == "claude" {
		it := c.claude.Models.ListAutoPaging(ctx, claudeModels)
		for it.Next() {
			ids = append(ids, it.Current().ID)
		}
		if err := it.Err(); err != nil {
			return nil, explain(err)
		}
	} else {
		if c.provider == "openrouter" { // daftar modelnya terbuka untuk umum, jadi kuncinya diperiksa sendiri
			var any map[string]any
			if err := c.call(ctx, http.MethodGet, "/key", nil, &any); err != nil {
				return nil, err
			}
		}
		var v struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := c.call(ctx, http.MethodGet, "/models", nil, &v); err != nil {
			return nil, err
		}
		for _, m := range v.Data {
			ids = append(ids, strings.TrimPrefix(m.ID, "models/"))
		}
	}
	out := []Model{}
	for _, id := range ids {
		if id != "" && !slices.ContainsFunc(notText, func(s string) bool { return strings.Contains(id, s) }) {
			out = append(out, Model{id, c.provider == "openrouter" && isFree(id)})
		}
	}
	slices.SortStableFunc(out, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

var notText = []string{"embed", "tts", "whisper", "image", "imagen", "audio", "veo", "guard", "moderation", "realtime", "transcribe", "-live", "aqa", "dall-e", "sora", "lyria", "robotics", "computer-use", "ocr"}
