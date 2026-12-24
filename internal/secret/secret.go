// Package secret mengenkripsi token OAuth dan menandatangani URL media.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

type Box struct {
	aead cipher.AEAD
	mac  []byte
}

func New(appKey string) (*Box, error) {
	enc, err := hkdf.Key(sha256.New, []byte(appKey), nil, "siar/token-encryption", 32)
	if err != nil {
		return nil, err
	}
	mac, err := hkdf.Key(sha256.New, []byte(appKey), nil, "siar/media-url", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(enc)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead, mac: mac}, nil
}

func (b *Box) Seal(plain string) []byte {
	if plain == "" {
		return nil
	}
	return b.aead.Seal(nil, nil, []byte(plain), nil)
}

func (b *Box) Open(sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	out, err := b.aead.Open(nil, nil, sealed, nil)
	if err != nil {
		return "", errors.New("token tidak bisa didekripsi; apakah APP_KEY berubah?")
	}
	return string(out), nil
}

func (b *Box) Sign(msg string) string {
	h := hmac.New(sha256.New, b.mac)
	h.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (b *Box) Verify(msg, sig string) bool {
	return hmac.Equal([]byte(b.Sign(msg)), []byte(sig))
}

// Random menghasilkan token acak 256-bit.
func Random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Hash dipakai untuk menyimpan token sesi/state tanpa bentuk aslinya.
func Hash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
