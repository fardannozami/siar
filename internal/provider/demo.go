package provider

import (
	"context"
	"net/url"
	"time"
)

// Demo mensimulasikan platform untuk mencoba aplikasi tanpa kredensial (DEMO=true).
type Demo struct{ Redirect string }

func (*Demo) ID() string                   { return "demo" }
func (*Demo) Name() string                 { return "Demo" }
func (*Demo) RefreshBefore() time.Duration { return 0 }
func (p *Demo) AuthURL(state string) string {
	return p.Redirect + "?" + url.Values{"code": {"demo"}, "state": {state}}.Encode()
}
func (*Demo) Exchange(context.Context, string) (Token, error)   { return Token{Access: "demo"}, nil }
func (*Demo) Refresh(_ context.Context, t Token) (Token, error) { return t, nil }
func (*Demo) Accounts(context.Context, Token) ([]Account, error) {
	return []Account{{"demo", "Akun Demo", "demo", ""}}, nil
}
func (*Demo) Validate(p Post) []string {
	if p.Content == "" && len(p.Media) == 0 {
		return []string{"isi teks atau media"}
	}
	return nil
}
func (*Demo) Step(ctx context.Context, j *Job) (Result, error) {
	if j.State["sent"] == "" {
		j.State["sent"] = "1"
		return Result{Wait: 2 * time.Second}, j.Save(ctx)
	}
	return Result{Done: true, ExternalID: "demo"}, nil
}
