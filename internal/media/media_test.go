package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fardannozami/siar/internal/secret"
)

func library(t *testing.T) *Library {
	t.Helper()
	box, _ := secret.New(strings.Repeat("k", 32))
	l, err := New(t.TempDir(), "https://x", box)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func segment(marker byte, body string) []byte {
	n := len(body) + 2
	return append([]byte{0xFF, marker, byte(n >> 8), byte(n)}, body...)
}

func TestSaveJPEGStripsMetadata(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 40))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	img.Set(1, 1, color.White)
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := string(orientationSegment(6)[4:]) + "GPS-RAHASIA" // orientasi 6 diikuti data lain
	in := append([]byte{0xFF, 0xD8}, segment(0xE1, exif)...)
	in = append(in, segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00GPS-RAHASIA")...)
	in = append(in, segment(0xE2, "ICC_PROFILE\x00\x01\x01warna")...)
	in = append(in, segment(0xE2, "MPF\x00GPS-RAHASIA")...)
	in = append(in, segment(0xED, "GPS-RAHASIA")...)
	in = append(in, segment(0xFE, "GPS-RAHASIA")...)
	in = append(in, plain.Bytes()[2:]...)
	in = append(in, "GPS-RAHASIA setelah akhir gambar"...)

	l := library(t)
	m, err := l.Save(t.Context(), "a.jpg", bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(l.Path(m.Path))
	if err != nil || m.Size != int64(len(out)) {
		t.Fatalf("ukuran %d, file %d, %v", m.Size, len(out), err)
	}
	if bytes.Contains(out, []byte("RAHASIA")) {
		t.Fatal("metadata masih ada")
	}
	if !bytes.Contains(out, []byte("ICC_PROFILE")) || !bytes.Contains(out, orientationSegment(6)) || orientation(orientationSegment(6)[4:]) != 6 {
		t.Fatal("warna atau orientasi hilang")
	}
	a, err1 := jpeg.Decode(bytes.NewReader(plain.Bytes()))
	b, err2 := jpeg.Decode(bytes.NewReader(out))
	if err1 != nil || err2 != nil || !bytes.Equal(a.(*image.YCbCr).Y, b.(*image.YCbCr).Y) {
		t.Fatalf("gambar berubah: %v %v", err1, err2)
	}
	if left, _ := filepath.Glob(filepath.Join(l.dir, ".upload-*")); len(left) > 0 {
		t.Fatalf("file sementara tertinggal: %v", left)
	}
	if _, err := l.Save(t.Context(), "b.jpg", bytes.NewReader(in[:300])); err != ErrUnsupported {
		t.Fatalf("JPEG rusak: %v", err)
	}
}

func TestSaveVideoStripsMetadata(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg tidak ada")
	}
	for _, ext := range []string{"mp4", "mov"} {
		src := filepath.Join(t.TempDir(), "a."+ext)
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=d=1:s=64x48:r=10", "-pix_fmt", "yuv420p",
			"-metadata", "location=-07.2575+112.7521/", "-metadata", "comment=RAHASIA", src).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		raw, _ := os.ReadFile(src)
		tags := func(p string) string {
			b, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "format_tags:stream_tags", p).Output()
			return string(b)
		}
		if v := tags(src); !strings.Contains(v, "112.75") || !strings.Contains(v, "RAHASIA") {
			t.Fatal("contoh tidak memuat lokasi")
		}
		l := library(t)
		m, err := l.Save(t.Context(), "a."+ext, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := os.ReadFile(l.Path(m.Path))
		if strings.Contains(tags(l.Path(m.Path)), "112.75") || bytes.Contains(out, []byte("RAHASIA")) || len(out) != len(raw) {
			t.Errorf("%s: metadata masih ada", ext)
		}
		if m.Width != 64 || m.DurationMS != 1000 {
			t.Errorf("%s: %+v", ext, m)
		}
		hash := func(p string) string {
			b, err := exec.Command("ffmpeg", "-v", "error", "-i", p, "-f", "framemd5", "-").CombinedOutput()
			if err != nil {
				t.Fatalf("%v %s", err, b)
			}
			return string(b)
		}
		if hash(src) != hash(l.Path(m.Path)) {
			t.Errorf("%s: isi video berubah", ext)
		}
		if _, err := l.Save(t.Context(), "b."+ext, bytes.NewReader(raw[:len(raw)-20])); err != ErrUnsupported {
			t.Errorf("%s terpotong: %v", ext, err)
		}
	}
}
