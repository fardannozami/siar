package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

var errBroken = errors.New("struktur file rusak")

// stripJPEG menyalin JPEG tanpa metadata (lokasi GPS, kamera, thumbnail) dan tanpa
// mengompres ulang gambarnya. Orientasi dipertahankan supaya foto tidak terputar.
func stripJPEG(dst io.Writer, src io.Reader) error {
	r, w := bufio.NewReader(src), bufio.NewWriter(dst)
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return errBroken
	}
	_, _ = w.Write(soi[:])
	for {
		b, err := r.ReadByte()
		if err != nil || b != 0xFF {
			return errBroken
		}
		for b == 0xFF { // boleh ada byte pengisi
			if b, err = r.ReadByte(); err != nil {
				return errBroken
			}
		}
		if b == 0xD9 { // data setelah EOI (mis. gambar kedua dari HP) ikut dibuang
			_, _ = w.Write([]byte{0xFF, 0xD9})
			return w.Flush()
		}
		var size [2]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return errBroken
		}
		n := int(binary.BigEndian.Uint16(size[:])) - 2
		if n < 0 {
			return errBroken
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return errBroken
		}
		keep := true
		switch {
		case b == 0xE1:
			keep = false
			if o := orientation(body); o > 1 {
				_, _ = w.Write(orientationSegment(o))
			}
		case b == 0xE2: // hanya profil warna
			keep = bytes.HasPrefix(body, []byte("ICC_PROFILE\x00"))
		case b == 0xE0, b == 0xEE: // JFIF dan Adobe menentukan cara membaca warna
		case b >= 0xE0 && b <= 0xEF, b == 0xFE:
			keep = false
		}
		if keep {
			_, _ = w.Write([]byte{0xFF, b})
			_, _ = w.Write(size[:])
			_, _ = w.Write(body)
		}
		if b == 0xDA {
			if ended, err := copyScan(w, r); ended || err != nil {
				return err
			}
		}
	}
}

// copyScan menyalin data gambar sampai tepat sebelum penanda berikutnya.
// Foto tanpa penanda akhir tetap diterima, seperti di kebanyakan aplikasi.
func copyScan(w *bufio.Writer, r *bufio.Reader) (ended bool, err error) {
	for {
		p, err := r.Peek(2)
		if len(p) < 2 {
			if err != io.EOF {
				return false, err
			}
			_, _ = w.Write(p)
			_, _ = w.Write([]byte{0xFF, 0xD9})
			return true, w.Flush()
		}
		if n := p[1]; p[0] == 0xFF && n != 0 && n != 0xFF && (n < 0xD0 || n > 0xD7) {
			return false, nil
		}
		if err := w.WriteByte(p[0]); err != nil {
			return false, err
		}
		_, _ = r.Discard(1)
	}
}

// orientation membaca tag 0x0112 dari segmen Exif; 0 bila tidak ada.
func orientation(seg []byte) uint16 {
	t, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00"))
	if !ok || len(t) < 8 {
		return 0
	}
	var o binary.ByteOrder = binary.BigEndian
	if string(t[:2]) == "II" {
		o = binary.LittleEndian
	}
	off := uint64(o.Uint32(t[4:]))
	if off+2 > uint64(len(t)) {
		return 0
	}
	for i := range uint64(o.Uint16(t[off:])) {
		e := off + 2 + i*12
		if e+12 > uint64(len(t)) {
			return 0
		}
		if o.Uint16(t[e:]) == 0x0112 {
			if v := o.Uint16(t[e+8:]); v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}

func orientationSegment(v uint16) []byte {
	return append([]byte{0xFF, 0xE1, 0, 34}, append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01"),
		0, byte(v), 0, 0, 0, 0, 0, 0)...)
}

// stripVideo menghapus metadata MP4/MOV (lokasi, nama HP) langsung di tempatnya.
// Ukuran dan posisi kotak tidak berubah, jadi video tidak perlu disusun ulang.
func stripVideo(f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return stripBoxes(f, 0, st.Size(), 0)
}

func stripBoxes(f *os.File, off, end int64, depth int) error {
	for off+8 <= end {
		var h [16]byte
		if _, err := f.ReadAt(h[:8], off); err != nil {
			return errBroken
		}
		size, head := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
		switch size {
		case 0:
			size = end - off
		case 1:
			if _, err := f.ReadAt(h[8:], off+8); err != nil {
				return errBroken
			}
			size, head = int64(binary.BigEndian.Uint64(h[8:])), 16
		}
		if size < head || size > end-off {
			return errBroken
		}
		switch string(h[4:8]) {
		case "moov", "trak":
			if depth < 4 {
				if err := stripBoxes(f, off+head, off+size, depth+1); err != nil {
					return err
				}
			}
		case "udta", "meta", "uuid":
			if _, err := f.WriteAt([]byte("free"), off+4); err != nil {
				return err
			}
			if _, err := io.Copy(io.NewOffsetWriter(f, off+head), io.LimitReader(zeros{}, size-head)); err != nil {
				return err
			}
		}
		off += size
	}
	return nil
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
