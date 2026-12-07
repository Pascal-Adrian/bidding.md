package user

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// tokenBytes is the size of a session token: 256 bits of randomness, far beyond guessing.
const tokenBytes = 32

// newSessionToken returns a random token for the cookie and the SHA-256 of it for the
// sessions table. Only the hash is stored, so someone who reads the table can't log in.
// SHA-256 (not argon2) is enough here: the token is random, not a human-chosen password.
func newSessionToken() (token string, hash []byte) {
	b := make([]byte, tokenBytes)
	rand.Read(b)                                    // never fails since Go 1.24
	token = base64.RawURLEncoding.EncodeToString(b) // URL/cookie-safe characters only
	return token, hashToken(token)
}

// hashToken is how a token from a cookie is looked up in the sessions table.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
