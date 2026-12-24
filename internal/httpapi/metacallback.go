package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/secret"
)

// signedUser membaca kabar dari Meta. Tidak ada sesi: keasliannya dibuktikan tanda tangan.
func (s *Server) signedUser(w http.ResponseWriter, r *http.Request) (providerID, userID string, err error) {
	p, _ := s.Providers.Get(r.PathValue("provider"))
	n, ok := p.(provider.Notifier)
	if !ok {
		return "", "", fail(http.StatusNotFound, "platform tidak mendukung panggilan ini")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	id, err := n.SignedUser(r.PostFormValue("signed_request"))
	if err != nil {
		slog.Warn("panggilan platform ditolak", "provider", p.ID(), "path", r.URL.Path, "err", err)
		return "", "", fail(http.StatusBadRequest, "signed_request tidak sah")
	}
	return p.ID(), id, nil
}

// deauthorized dipanggil saat pengguna mencabut izin Siar di platformnya.
func (s *Server) deauthorized(w http.ResponseWriter, r *http.Request) error {
	p, id, err := s.signedUser(w, r)
	if err != nil {
		return err
	}
	n, err := s.Store.DisconnectAccount(r.Context(), p, id)
	if err != nil {
		return err
	}
	slog.Info("izin dicabut dari platform", "provider", p, "kanal", n)
	return reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// deletionRequested dipanggil saat pengguna meminta datanya dihapus lewat platformnya.
func (s *Server) deletionRequested(w http.ResponseWriter, r *http.Request) error {
	p, id, err := s.signedUser(w, r)
	if err != nil {
		return err
	}
	code := secret.Random()
	n, err := s.Store.DeleteAccountData(r.Context(), p, id, code)
	if err != nil {
		return err
	}
	slog.Info("data dihapus atas permintaan platform", "provider", p, "kanal", n)
	return reply(w, http.StatusOK, map[string]string{"url": s.Config.PublicURL + "/data-deletion?id=" + code, "confirmation_code": code})
}
