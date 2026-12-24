package httpapi

import (
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	bodyTimeout = 30 * time.Second // seluruh isi permintaan biasa
	uploadStall = time.Minute      // unggahan boleh lama asal datanya terus mengalir
)

// bodyDeadline memutus klien yang menggantung saat mengirim isi permintaan.
func bodyDeadline(next http.Handler, total, stall time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			b := &timedBody{ReadCloser: r.Body, rc: http.NewResponseController(w)}
			if r.URL.Path == "/api/media" || strings.HasPrefix(r.URL.Path, "/u/") {
				b.stall = stall
			} else {
				_ = b.rc.SetReadDeadline(time.Now().Add(total))
			}
			r.Body = b
		}
		next.ServeHTTP(w, r)
	})
}

type timedBody struct {
	io.ReadCloser
	rc    *http.ResponseController
	stall time.Duration // 0 = batas total sudah dipasang
}

func (b *timedBody) Read(p []byte) (int, error) {
	if b.stall > 0 {
		_ = b.rc.SetReadDeadline(time.Now().Add(b.stall))
	}
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		// Setelah isi habis, batasnya harus dilepas: server terus membaca koneksi,
		// dan batas yang lewat akan membatalkan handler yang masih bekerja.
		_ = b.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}
