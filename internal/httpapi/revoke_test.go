package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

func TestDisconnectRevokesTikTok(t *testing.T) {
	e := newEnv(t)
	var me store.User
	e.call(e.c, "GET", "/api/me", nil, 200, &me)

	var got []string
	status, body := 200, ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+" "+r.FormValue("client_key")+" "+r.FormValue("client_secret")+" "+r.FormValue("token"))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer ts.Close()
	tt := provider.NewTikTok("kunci", "rahasia", "r")
	tt.API = ts.URL
	e.srv.Providers = provider.NewRegistry(e.demo, tt)

	for _, c := range []struct {
		status int
		body   string
		failed bool
	}{
		{200, "", false},
		{200, "{}", false},
		{200, `{"error":"invalid_request","error_description":"salah"}`, true},
		{500, "", true},
	} {
		got, status, body = nil, c.status, c.body
		must(t, e.st.UpsertChannels(t.Context(), me.ID, "tiktok",
			provider.Token{Access: "akses", Refresh: "segar", ExpiresAt: time.Now().Add(time.Hour)},
			[]provider.Account{{ExternalID: "tt1", Name: "Uji"}}))
		var cs []store.Channel
		e.call(e.c, "GET", "/api/channels", nil, 200, &cs)
		if len(cs) != 1 {
			t.Fatalf("kanal: %+v", cs)
		}
		e.call(e.newUser(), "DELETE", "/api/channels/"+cs[0].ID, nil, 404, nil)
		if len(got) != 0 {
			t.Fatal("pengguna lain bisa mencabut izin", got)
		}
		var res struct {
			Failed bool `json:"revoke_failed"`
		}
		e.call(e.c, "DELETE", "/api/channels/"+cs[0].ID, nil, 200, &res)
		if len(got) != 1 || got[0] != "/v2/oauth/revoke/ kunci rahasia akses" || res.Failed != c.failed {
			t.Fatalf("%+v: %v %+v", c, got, res)
		}
		// Kanal tetap terputus walau pencabutan gagal.
		e.call(e.c, "GET", "/api/channels", nil, 200, &cs)
		if len(cs) != 0 {
			t.Fatalf("kanal masih ada: %+v", cs)
		}
	}
}
