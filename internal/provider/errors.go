package provider

import (
	"errors"
	"fmt"
	"net"
	"net/http"
)

type Kind int

const (
	Transient Kind = iota // coba lagi
	Permanent             // platform menolak; jangan coba lagi
	Auth                  // akun harus dihubungkan ulang
	Uncertain             // mungkin sudah terbit; pengguna harus memeriksa
)

type Error struct {
	Kind   Kind
	Status int // status HTTP, 0 bila tidak ada respons
	Msg    string
	Err    error
	// NotSent: gagal sebelum langkah yang mengirim, jadi aman diulang apa pun penyebabnya.
	NotSent bool
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

func notSent(err error) error {
	e := Error{Kind: KindOf(err), Msg: err.Error(), Err: err, NotSent: true}
	if pe, ok := errors.AsType[*Error](err); ok {
		e.Status = pe.Status
	}
	return &e
}

func permanent(format string, a ...any) error {
	return &Error{Kind: Permanent, Msg: fmt.Sprintf(format, a...)}
}

// KindOf menganggap error tak dikenal (jaringan, dsb.) sebagai sementara.
func KindOf(err error) Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return Transient
}

func kindFromStatus(status int) Kind {
	switch {
	case status == http.StatusUnauthorized:
		return Auth
	case status == http.StatusTooManyRequests, status == http.StatusRequestTimeout, status >= 500:
		return Transient
	default:
		return Permanent
	}
}

// commitFailed mengklasifikasikan kegagalan request yang menerbitkan konten
// pada platform tanpa cara memeriksa hasilnya. Hanya penolakan eksplisit atau
// koneksi yang tidak pernah terbentuk yang dianggap "pasti belum terbit".
func (j *Job) commitFailed(err error) error {
	e, isAPI := errors.AsType[*Error](err)
	op, isNet := errors.AsType[*net.OpError](err)
	rejected := isAPI && e.Status >= 400 && e.Status < 500 && e.Status != http.StatusRequestTimeout
	if rejected || (isNet && op.Op == "dial") {
		j.rollback()
		return err
	}
	return &Error{Kind: Uncertain, Err: err,
		Msg: "Koneksi terputus saat menerbitkan. Konten mungkin sudah terbit; periksa akun Anda sebelum mencoba lagi. (" + err.Error() + ")"}
}

func errUnknownOutcome() error {
	return &Error{Kind: Uncertain, Msg: "Proses terhenti tepat saat menerbitkan. Konten mungkin sudah terbit; periksa akun Anda sebelum mencoba lagi."}
}
