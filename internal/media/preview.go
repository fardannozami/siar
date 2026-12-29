package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
)

// Preview menyimpan satu gambar kecil dari video. Butuh ffmpeg.
func (l *Library) Preview(ctx context.Context, m store.Media) (store.Media, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	at := "0"
	if m.DurationMS > 2000 { // gambar pertama sering masih hitam
		at = "1"
	}
	p := store.Media{Path: secret.Random() + ".jpg", MIME: "image/jpeg"}
	out := l.Path(p.Path)
	msg, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file", "-ss", at, "-i", l.Path(m.Path),
		"-frames:v", "1", "-vf", "scale='min(720,iw)':-2", "-q:v", "4", "-f", "mjpeg", out).CombinedOutput()
	if err == nil {
		var st os.FileInfo
		if st, err = os.Stat(out); err == nil && st.Size() > 0 {
			p.Size = st.Size()
			return p, nil
		}
	}
	_ = os.Remove(out)
	return store.Media{}, fmt.Errorf("pratinjau video gagal dibuat: %v %s", err, msg)
}
