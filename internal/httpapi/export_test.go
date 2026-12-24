package httpapi

import "golang.org/x/crypto/bcrypt"

// Hash sekuat produksi membuat tes login memakan beberapa menit.
func init() {
	bcryptCost = bcrypt.MinCost
	dummyHash, _ = bcrypt.GenerateFromPassword([]byte("siar-dummy-password"), bcryptCost)
}
