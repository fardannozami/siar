package httpapi

import (
	"fmt"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/fardannozami/siar/internal/config"
)

func TestLimiterBounded(t *testing.T) {
	var l limiter
	for i := range maxLimiterKeys * 3 {
		l.allow(map[string]int{fmt.Sprint(i): 1})
	}
	if len(l.hits) > maxLimiterKeys {
		t.Fatalf("pembatas menyimpan %d kunci", len(l.hits))
	}
	if l.allow(map[string]int{"a": 1}); l.allow(map[string]int{"a": 1}) {
		t.Fatal("batas tidak berlaku")
	}
}

func TestClientIP(t *testing.T) {
	s := &Server{Config: config.Config{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}}
	for _, c := range []struct {
		remote string
		xff    []string
		want   string
	}{
		{"127.0.0.1:1", []string{"1.2.3.4", "203.0.113.9"}, "203.0.113.9"}, // ngrok: header palsu lebih dulu
		{"127.0.0.1:1", []string{"1.2.3.4, 203.0.113.9"}, "203.0.113.9"},
		{"127.0.0.1:1", []string{"2001:db8:1:2:3::4"}, "2001:db8:1:2::/64"},
		{"127.0.0.1:1", []string{"ngawur"}, "127.0.0.1"},
		{"127.0.0.1:1", nil, "127.0.0.1"},
		{"192.168.1.5:1", []string{"203.0.113.9"}, "192.168.1.5"}, // bukan lewat proxy
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header["X-Forwarded-For"] = c.xff
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s %v: %s, ingin %s", c.remote, c.xff, got, c.want)
		}
	}
}
