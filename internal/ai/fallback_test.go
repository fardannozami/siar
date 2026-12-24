package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fardannozami/siar/internal/store"
)

func TestFallback(t *testing.T) {
	old := tryTimeout
	tryTimeout = 200 * time.Millisecond
	defer func() { tryTimeout = old }()
	status := map[string]int{}
	var tried []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		tried = append(tried, in.Model)
		switch s := status[in.Model]; s {
		case 0:
			fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"gaya\":\"santai\"}"}}]}`)
		case -1: // diam sampai klien menyerah
			<-r.Context().Done()
		default:
			w.WriteHeader(s)
		}
	}))
	defer ts.Close()
	const a, b, c = "gemini-3.8-flash", "gemini-3.6-flash", "gemini-3.5-flash-lite"
	for name, x := range map[string]struct {
		provider, model string
		status          map[string]int
		tried           []string
		switches        int
		err             string
	}{
		"lancar":               {"gemini", a, nil, []string{a, a}, 0, ""},
		"penuh":                {"gemini", a, map[string]int{a: 503}, []string{a, b, b}, 1, ""},
		"menggantung":          {"gemini", a, map[string]int{a: -1, b: 429}, []string{a, b, c, c}, 2, ""},
		"cadangan tidak ada":   {"gemini", c, map[string]int{c: 503, a: 404}, []string{c, a, b, b}, 2, ""},
		"semua penuh":          {"gemini", a, map[string]int{a: 429, b: 503, c: 503}, []string{a, b, c}, 2, "Kuota"},
		"kunci salah":          {"gemini", a, map[string]int{a: 401}, []string{a}, 0, "Kunci"},
		"openrouter berbayar":  {"openrouter", "mahal/model", map[string]int{"mahal/model": 503}, []string{"mahal/model"}, 0, "penuh"},
		"tanpa model cadangan": {"openai", "gpt", map[string]int{"gpt": 503}, []string{"gpt"}, 0, "penuh"},
	} {
		status, tried = x.status, nil
		cl, err := New(store.AISettings{Provider: x.provider, Key: "k", Model: x.model}, true)
		if err != nil {
			t.Fatal(err)
		}
		cl.base = ts.URL
		switches := 0
		cl.OnSwitch(func(string, string) { switches++ })
		_, err = cl.Learn(t.Context(), store.Persona{}, nil, []string{"x"})
		if x.err == "" && err == nil { // panggilan berikutnya langsung ke model yang berhasil
			_, err = cl.Learn(t.Context(), store.Persona{}, nil, []string{"x"})
		}
		if (x.err == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), x.err) || !slices.Equal(tried, x.tried) || switches != x.switches {
			t.Errorf("%s: %v %v %d", name, err, tried, switches)
		}
	}
}
