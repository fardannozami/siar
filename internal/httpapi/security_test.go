package httpapi_test

import (
	"strings"
	"testing"
)

func TestLoginLongInput(t *testing.T) {
	e := newEnv(t)
	for range 60 { // ditolak sebelum dicatat, jadi tidak pernah menjadi 429
		e.call(e.c, "POST", "/api/auth/login", map[string]string{"email": strings.Repeat("a", 300), "password": "x"}, 401, nil)
	}
}
