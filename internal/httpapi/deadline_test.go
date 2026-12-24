package httpapi

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBodyDeadline(t *testing.T) {
	const limit = 200 * time.Millisecond
	ts := httptest.NewServer(bodyDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tolak") != "" { // mis. 401: isi tidak pernah dibaca handler
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestTimeout)
			return
		}
		select { // pekerjaan panjang setelah isi terbaca tidak boleh dibatalkan
		case <-r.Context().Done():
			w.WriteHeader(499)
		case <-time.After(3 * limit):
			_, _ = io.WriteString(w, "ok")
		}
	}), limit, limit))
	defer ts.Close()

	send := func(path, header string, gap time.Duration, chunks int) string {
		c, err := net.Dial("tcp", ts.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(c, "POST %s HTTP/1.1\r\nHost: x\r\n%sContent-Length: 6\r\n\r\n", path, header)
		for range chunks {
			time.Sleep(gap)
			_, _ = io.WriteString(c, "x")
		}
		// Tanpa Connection: close, server menunggu sisa isi sebelum menjawab.
		line, _ := bufio.NewReader(c).ReadString('\n')
		return line
	}
	for _, c := range []struct {
		name, path, header string
		gap                time.Duration
		chunks             int
		want               string
	}{
		{"cepat", "/mcp", "", 0, 6, "200"},
		{"menggantung", "/mcp", "", 0, 2, "408"},
		{"menetes", "/mcp", "", limit / 2, 6, "408"},
		{"unggahan lambat tetapi mengalir", "/api/media", "", limit / 2, 6, "200"},
		{"unggahan menggantung", "/u/a/b/c", "", 0, 2, "408"},
		{"ditolak lalu menggantung", "/mcp", "X-Tolak: 1\r\n", 0, 2, "401"},
		{"unggahan ditolak lalu menggantung", "/api/media", "X-Tolak: 1\r\n", 0, 2, "401"},
	} {
		if got := send(c.path, c.header, c.gap, c.chunks); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, ingin %s", c.name, got, c.want)
		}
	}
}
