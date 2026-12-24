// Package config membaca konfigurasi dari environment.
package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type OAuthApp struct{ ID, Secret string }

func (a OAuthApp) Configured() bool { return a.ID != "" && a.Secret != "" }

type Config struct {
	Addr              string
	PublicURL         string // tanpa garis miring di akhir
	DatabaseURL       string
	AppKey            string
	DataDir           string
	AllowRegistration bool
	Demo              bool
	ContactEmail      string // tampil di /privacy; kosong = halaman itu tidak ada
	Workers           int
	MaxUploadBytes    int64

	Google OAuthApp // untuk masuk ke Siar

	Instagram, Threads, YouTube, TikTok, LinkedIn OAuthApp

	LinkedInPages   bool
	LinkedInVersion string
	MetaVersion     string

	AILocal bool // alamat API AI boleh menunjuk ke jaringan server

	TrustedProxies []netip.Prefix // proxy yang X-Forwarded-For-nya dipercaya
}

func (c Config) Secure() bool { return strings.HasPrefix(c.PublicURL, "https://") }

func Load() (Config, error) {
	_ = godotenv.Load() // .env opsional
	c := Config{
		Addr:              env("ADDR", "127.0.0.1:8080"),
		PublicURL:         strings.TrimRight(env("PUBLIC_URL", "http://localhost:8080"), "/"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		AppKey:            os.Getenv("APP_KEY"),
		DataDir:           env("DATA_DIR", "./data"),
		AllowRegistration: os.Getenv("ALLOW_REGISTRATION") == "true",
		Demo:              os.Getenv("DEMO") == "true",
		ContactEmail:      os.Getenv("CONTACT_EMAIL"),
		Google:            app("GOOGLE"),
		Instagram:         app("INSTAGRAM"),
		Threads:           app("THREADS"),
		YouTube:           app("YOUTUBE"),
		TikTok:            app("TIKTOK"),
		LinkedIn:          app("LINKEDIN"),
		LinkedInPages:     os.Getenv("LINKEDIN_PAGES") == "true",
		LinkedInVersion:   env("LINKEDIN_VERSION", "202611"),
		MetaVersion:       env("META_VERSION", "v27.0"),
		AILocal:           os.Getenv("AI_ALLOW_LOCAL") == "true",
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL wajib diisi"))
	}
	if len(c.AppKey) < 32 {
		errs = append(errs, errors.New("APP_KEY wajib diisi minimal 32 karakter (buat dengan: openssl rand -hex 32)"))
	}
	if u, err := url.Parse(c.PublicURL); err != nil || u.Host == "" {
		errs = append(errs, fmt.Errorf("PUBLIC_URL tidak valid: %q", c.PublicURL))
	}
	if a, err := mail.ParseAddress(c.ContactEmail); c.ContactEmail != "" && (err != nil || a.Address != c.ContactEmail) {
		errs = append(errs, fmt.Errorf("CONTACT_EMAIL tidak valid: %q", c.ContactEmail))
	}
	var err error
	if c.Workers, err = strconv.Atoi(env("WORKERS", "4")); err != nil || c.Workers < 1 {
		errs = append(errs, errors.New("WORKERS harus angka >= 1"))
	}
	mb, err := strconv.ParseInt(env("MAX_UPLOAD_MB", "1024"), 10, 64)
	if err != nil || mb < 1 {
		errs = append(errs, errors.New("MAX_UPLOAD_MB harus angka >= 1"))
	}
	c.MaxUploadBytes = mb << 20
	for _, v := range strings.Split(env("TRUSTED_PROXIES", "127.0.0.0/8,::1/128"), ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES tidak valid: %q harus berupa CIDR, mis. 172.17.0.0/16", v))
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	return c, errors.Join(errs...)
}

func app(prefix string) OAuthApp {
	return OAuthApp{ID: os.Getenv(prefix + "_CLIENT_ID"), Secret: os.Getenv(prefix + "_CLIENT_SECRET")}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
