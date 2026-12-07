package user

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// argonParams are the argon2id cost settings. They are written into every hash string, so
// raising them later only affects new hashes; old ones still verify with their own settings.
type argonParams struct {
	memoryKiB uint32
	time      uint32
	threads   uint8
	saltLen   uint32
	keyLen    uint32
}

// defaultParams follow the OWASP Password Storage Cheat Sheet minimum for argon2id:
// 19 MiB of memory, 2 iterations, 1 degree of parallelism.
var defaultParams = argonParams{memoryKiB: 19 * 1024, time: 2, threads: 1, saltLen: 16, keyLen: 32}

var errMalformedHash = errors.New("user: malformed password hash")

// hashPassword returns an argon2id hash in the standard (PHC) string format that other
// argon2 libraries also read: $argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash> (base64, no padding).
func hashPassword(password string, p argonParams) string {
	salt := make([]byte, p.saltLen)
	rand.Read(salt) // crypto/rand.Read never fails (it crashes the program instead, since Go 1.24)
	key := argon2.IDKey([]byte(password), salt, p.time, p.memoryKiB, p.threads, p.keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.memoryKiB, p.time, p.threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// verifyPassword reports whether password matches encoded. It re-runs argon2id with the salt
// and settings stored in encoded and compares in constant time, so the time taken doesn't
// reveal how many bytes matched. A malformed hash is an error, not a mismatch.
func verifyPassword(password, encoded string) (bool, error) {
	// "$argon2id$v=19$m=..,t=..,p=..$salt$hash" splits into 6 parts; the first is empty.
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errMalformedHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errMalformedHash
	}
	var p argonParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memoryKiB, &p.time, &p.threads); err != nil ||
		p.memoryKiB == 0 || p.time == 0 || p.threads == 0 {
		return false, errMalformedHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errMalformedHash
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errMalformedHash
	}

	got := argon2.IDKey([]byte(password), salt, p.time, p.memoryKiB, p.threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// dummyHash is checked against when a login names an unknown email, so that answer takes as
// long as a wrong password and response times don't reveal which emails have accounts.
// Computed on first use (sync.OnceValue) rather than at startup.
var dummyHash = sync.OnceValue(func() string {
	return hashPassword("dummy password, never matches a real login", defaultParams)
})
