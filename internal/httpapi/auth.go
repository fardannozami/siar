package httpapi

import (
	"errors"
	"net/http"
	"net/mail"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/fardannozami/siar/internal/secret"
	"github.com/fardannozami/siar/internal/store"
)

const (
	cookieName = "siar_session"
	sessionTTL = 30 * 24 * time.Hour
	maxEmail   = 254 // batas RFC 5321
	// Tiap kunci dibatasi panjangnya, jadi pembatas login memakai paling banyak beberapa MB.
	maxLimiterKeys = 10_000
)

// limiter membatasi percobaan login per kunci dalam jendela 15 menit.
type limiter struct {
	mu    sync.Mutex
	hits  map[string]int
	reset time.Time
}

func (l *limiter) allow(limits map[string]int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().After(l.reset) {
		l.hits, l.reset = map[string]int{}, time.Now().Add(15*time.Minute)
	}
	if len(l.hits) >= maxLimiterKeys { // butuh ribuan alamat berbeda; jangan biarkan memori tumbuh
		clear(l.hits)
	}
	ok := true
	for key, limit := range limits {
		l.hits[key]++
		ok = ok && l.hits[key] <= limit
	}
	return ok
}

func (s *Server) user(r *http.Request) (store.User, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return store.User{}, fail(http.StatusUnauthorized, "silakan masuk")
	}
	u, err := s.Store.UserBySession(r.Context(), c.Value)
	if errors.Is(err, store.ErrNotFound) {
		return u, fail(http.StatusUnauthorized, "sesi berakhir, silakan masuk lagi")
	}
	return u, err
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	has, err := s.Store.HasUsers(r.Context())
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]bool{"registration": !has || s.Config.AllowRegistration, "first_run": !has, "privacy": s.Config.ContactEmail != "", "google": s.Google != nil})
}

type credentials struct{ Email, Password, Name string }

func (s *Server) register(w http.ResponseWriter, r *http.Request) error {
	var in credentials
	if err := read(w, r, &in); err != nil {
		return err
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Name = strings.TrimSpace(in.Name)
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email || len(in.Email) > maxEmail {
		return fail(http.StatusUnprocessableEntity, "email tidak valid")
	}
	if err := checkPassword(in.Password); err != nil {
		return err
	}
	if in.Name == "" {
		return fail(http.StatusUnprocessableEntity, "nama wajib diisi")
	}
	if !s.logins.allow(map[string]int{"reg:" + s.clientIP(r): 10}) {
		return fail(http.StatusTooManyRequests, "terlalu banyak percobaan; coba lagi nanti")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
	if err != nil {
		return err
	}
	u, err := s.Store.CreateUser(r.Context(), store.NewUser{Email: in.Email, Name: in.Name, PasswordHash: string(hash)}, !s.Config.AllowRegistration)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fail(http.StatusForbidden, "pendaftaran ditutup")
	case errors.Is(err, store.ErrConflict):
		return fail(http.StatusConflict, "email sudah terdaftar")
	case err != nil:
		return err
	}
	return s.startSession(w, r, u)
}

var (
	bcryptCost   = 12 // diturunkan hanya di tes
	dummyHash, _ = bcrypt.GenerateFromPassword([]byte("siar-dummy-password"), bcryptCost)
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in credentials
	if err := read(w, r, &in); err != nil {
		return err
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if len(in.Email) > maxEmail || len(in.Password) > 72 {
		return fail(http.StatusUnauthorized, "email atau kata sandi salah")
	}
	// Batas per email digabung dengan alamat, supaya orang lain tidak bisa mengunci pemilik akun.
	ip := s.clientIP(r)
	if !s.logins.allow(map[string]int{"ip:" + ip: 50, "mail:" + in.Email + "|" + ip: 10}) {
		return fail(http.StatusTooManyRequests, "terlalu banyak percobaan; coba lagi dalam 15 menit")
	}
	u, hash, err := s.Store.UserByEmail(r.Context(), in.Email)
	if errors.Is(err, store.ErrNotFound) {
		hash = string(dummyHash) // samakan waktu respons
	} else if err != nil {
		return err
	}
	usable := hash != "" // akun yang dibuat lewat Google belum punya kata sandi
	if !usable {
		hash = string(dummyHash)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || !usable || u.ID == "" {
		return fail(http.StatusUnauthorized, "email atau kata sandi salah")
	}
	return s.startSession(w, r, u)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.openSession(w, r, u); err != nil {
		return err
	}
	return reply(w, http.StatusOK, u)
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request, u store.User) error {
	token := secret.Random()
	if err := s.Store.CreateSession(r.Context(), token, u.ID, sessionTTL); err != nil {
		return err
	}
	s.setCookie(w, token, int(sessionTTL.Seconds()))
	return nil
}

func (s *Server) setCookie(w http.ResponseWriter, v string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: v, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.Config.Secure(), SameSite: http.SameSiteLaxMode})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Store.DeleteSession(r.Context(), c.Value); err != nil {
			return err
		}
	}
	s.setCookie(w, "", -1)
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// clientIP mengembalikan alamat pengunjung sebagai kunci pembatas. X-Forwarded-For
// hanya dipercaya dari proxy tepercaya, dan hanya entri terakhir: itulah yang ditulis
// proxy, sedangkan entri sebelumnya bisa dipalsukan pengunjung.
func (s *Server) clientIP(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := ap.Addr().Unmap()
	if slices.ContainsFunc(s.Config.TrustedProxies, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		if v := r.Header.Values("X-Forwarded-For"); len(v) > 0 {
			last := v[len(v)-1]
			if fwd, err := netip.ParseAddr(strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])); err == nil {
				ip = fwd.Unmap()
			}
		}
	}
	if ip.Is6() { // satu pelanggan biasanya memegang satu /64
		if p, err := ip.WithZone("").Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}
