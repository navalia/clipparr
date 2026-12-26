package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
)

// iterations is what OWASP asks of PBKDF2 with SHA-256.
const iterations = 600_000

type password struct {
	Salt       []byte `json:"salt"`
	Hash       []byte `json:"hash"`
	Iterations int    `json:"iterations"`
}

func hashPassword(text string) (password, error) {
	stored := password{Salt: random(16), Iterations: iterations}
	var err error
	if stored.Hash, err = pbkdf2.Key(sha256.New, text, stored.Salt, stored.Iterations, sha256.Size); err != nil {
		return password{}, fmt.Errorf("hash the password: %w", err)
	}
	return stored, nil
}

func (p password) matches(text string) bool {
	hash, err := pbkdf2.Key(sha256.New, text, p.Salt, p.Iterations, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(hash, p.Hash) == 1
}

func random(length int) []byte {
	bytes := make([]byte, length)
	rand.Read(bytes) // It never fails: the program stops instead.
	return bytes
}
