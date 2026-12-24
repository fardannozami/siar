// Package media menyimpan file unggahan di disk dan membuat URL publiknya.
package media

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	_ "golang.org/x/image/webp"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
)

var (
	ErrUnsupported = errors.New("format tidak didukung; gunakan JPEG, PNG, WebP, MP4, atau MOV")
	ErrTooManyPix  = errors.New("resolusi gambar terlalu besar")
)

const (
	maxPixels = 60_000_000 // cegah decompression bomb
	urlTTL    = 24 * time.Hour
)

var extensions = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".jpg", "image/webp": ".jpg",
	"video/mp4": ".mp4", "video/quicktime": ".mov",
}

type Library struct {
	dir, publicURL string
	box            *secret.Box
}

func New(dataDir, publicURL string, box *secret.Box) (*Library, error) {
	dir, err := filepath.Abs(filepath.Join(dataDir, "media"))
	if err != nil {
		return nil, err
	}
	return &Library{dir, publicURL, box}, os.MkdirAll(dir, 0o750)
}

func (l *Library) Path(name string) string  { return filepath.Join(l.dir, filepath.Base(name)) }
func (l *Library) Remove(name string) error { return os.Remove(l.Path(name)) }

// PublicURL memberi platform akses sementara ke satu file.
func (l *Library) PublicURL(m store.Media) string {
	exp := strconv.FormatInt(time.Now().Add(urlTTL).Unix(), 10)
	return fmt.Sprintf("%s/m/%s/%s/%s%s", l.publicURL, exp, l.box.Sign(m.ID+"|"+exp), m.ID, filepath.Ext(m.Path))
}

func (l *Library) Verify(id, exp, sig string) bool {
	n, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && time.Now().Unix() < n && l.box.Verify(id+"|"+exp, sig)
}

// UploadPath memberi izin unggah sementara atas nama pengguna.
func (l *Library) UploadPath(userID string, until time.Time) string {
	exp := strconv.FormatInt(until.Unix(), 10)
	return fmt.Sprintf("/u/%s/%s/%s", userID, exp, l.box.Sign("upload|"+userID+"|"+exp))
}

func (l *Library) VerifyUpload(userID, exp, sig string) bool {
	return l.Verify("upload|"+userID, exp, sig)
}

// ForProvider menyiapkan media agar bisa dipakai paket provider.
func (l *Library) ForProvider(items []store.Media) []provider.Media {
	out := make([]provider.Media, len(items))
	for i, m := range items {
		out[i] = provider.Media{ID: m.ID, Path: l.Path(m.Path), URL: l.PublicURL(m), MIME: m.MIME, Size: m.Size,
			Width: m.Width, Height: m.Height, Duration: time.Duration(m.DurationMS) * time.Millisecond}
	}
	return out
}

// Save menyimpan unggahan. Jenis file ditentukan dari isinya, bukan dari nama.
// PNG dan WebP diubah ke JPEG karena Instagram hanya menerima JPEG.
func (l *Library) Save(ctx context.Context, filename string, r io.Reader) (store.Media, error) {
	br := bufio.NewReader(r)
	head, _ := br.Peek(512)
	mime := http.DetectContentType(head)
	if len(head) >= 12 && string(head[4:8]) == "ftyp" { // MOV tidak dikenali DetectContentType
		mime = "video/mp4"
		if string(head[8:12]) == "qt  " {
			mime = "video/quicktime"
		}
	}
	ext, ok := extensions[mime]
	if !ok {
		return store.Media{}, ErrUnsupported
	}
	tmp, err := os.CreateTemp(l.dir, ".upload-*")
	if err != nil {
		return store.Media{}, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	size, err := io.Copy(tmp, br)
	if err != nil {
		return store.Media{}, err
	}
	m := store.Media{Filename: filepath.Base(filename), Path: secret.Random() + ext, MIME: mime, Size: size}
	if ext == ".jpg" {
		if err := processImage(tmp, &m); err != nil {
			return store.Media{}, err
		}
	} else {
		if err := stripVideo(tmp); errors.Is(err, errBroken) {
			return store.Media{}, ErrUnsupported
		} else if err != nil {
			return store.Media{}, err
		}
		probe(ctx, tmp.Name(), &m)
	}
	if err := tmp.Close(); err != nil {
		return store.Media{}, err
	}
	return m, os.Rename(tmp.Name(), l.Path(m.Path))
}

func processImage(f *os.File, m *store.Media) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return ErrUnsupported
	}
	if cfg.Width*cfg.Height > maxPixels {
		return ErrTooManyPix
	}
	m.Width, m.Height = cfg.Width, cfg.Height
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if m.MIME == "image/jpeg" {
		return cleanJPEG(f, m)
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return ErrUnsupported
	}
	flat := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height)) // transparansi menjadi putih
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, src.Bounds().Min, draw.Over)
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := jpeg.Encode(f, flat, &jpeg.Options{Quality: 92}); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	m.MIME, m.Size = "image/jpeg", st.Size()
	return nil
}

// cleanJPEG mengganti isi f dengan versi tanpa metadata. Hasilnya tidak pernah
// lebih panjang dari aslinya, tetapi tetap ditulis lewat file lain agar aman.
func cleanJPEG(f *os.File, m *store.Media) error {
	out, err := os.OpenFile(f.Name()+".bersih", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	if err := stripJPEG(out, f); errors.Is(err, errBroken) {
		return ErrUnsupported
	} else if err != nil {
		return err
	}
	st, err := out.Stat()
	if err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	m.Size = st.Size()
	return os.Rename(out.Name(), f.Name())
}

// probe membaca dimensi dan durasi bila ffprobe tersedia. Tanpa ffprobe,
// batas durasi tidak bisa diperiksa sebelum dikirim ke platform.
func probe(ctx context.Context, path string, m *store.Media) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:format=duration", "-of", "json", path).Output()
	if err != nil {
		return
	}
	var v struct {
		Streams []struct{ Width, Height int }
		Format  struct{ Duration string }
	}
	if json.Unmarshal(out, &v) != nil {
		return
	}
	if len(v.Streams) > 0 {
		m.Width, m.Height = v.Streams[0].Width, v.Streams[0].Height
	}
	if sec, err := strconv.ParseFloat(v.Format.Duration, 64); err == nil {
		m.DurationMS = int64(sec * 1000)
	}
}
