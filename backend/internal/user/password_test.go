package user

import (
	"errors"
	"strings"
	"testing"
)

// cheapParams keep service tests fast; TestHashPasswordDefaultParams covers the real ones.
var cheapParams = argonParams{memoryKiB: 64, time: 1, threads: 1, saltLen: 16, keyLen: 32}

func TestHashPasswordDefaultParams(t *testing.T) {
	h := hashPassword("correct horse battery", defaultParams)
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash %q doesn't carry the OWASP parameters", h)
	}
	if ok, err := verifyPassword("correct horse battery", h); !ok || err != nil {
		t.Errorf("verify(right password) = %v, %v; want true, nil", ok, err)
	}
}

func TestVerifyPassword(t *testing.T) {
	h := hashPassword("correct horse battery", cheapParams)

	tests := []struct {
		name     string
		password string
		encoded  string
		wantOK   bool
		wantErr  error
	}{
		{name: "right password", password: "correct horse battery", encoded: h, wantOK: true},
		{name: "wrong password", password: "correct horse batterY", encoded: h},
		{name: "empty password", password: "", encoded: h},
		{name: "not argon2id", password: "x", encoded: "$2a$10$abcdefghijklmnopqrstuv", wantErr: errMalformedHash},
		{name: "garbage", password: "x", encoded: "hello", wantErr: errMalformedHash},
		{name: "zero memory", password: "x", encoded: "$argon2id$v=19$m=0,t=1,p=1$c2FsdA$aGFzaA", wantErr: errMalformedHash},
		{name: "wrong version", password: "x", encoded: "$argon2id$v=16$m=64,t=1,p=1$c2FsdA$aGFzaA", wantErr: errMalformedHash},
		{name: "bad base64", password: "x", encoded: "$argon2id$v=19$m=64,t=1,p=1$!!!$aGFzaA", wantErr: errMalformedHash},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := verifyPassword(tt.password, tt.encoded)
			if ok != tt.wantOK || !errors.Is(err, tt.wantErr) {
				t.Errorf("verify = %v, %v; want %v, %v", ok, err, tt.wantOK, tt.wantErr)
			}
		})
	}
}

// TestHashPasswordSalted checks that the same password hashes differently each time (random
// salt), so equal passwords can't be spotted in the table.
func TestHashPasswordSalted(t *testing.T) {
	if hashPassword("same password!", cheapParams) == hashPassword("same password!", cheapParams) {
		t.Error("two hashes of the same password are equal; salt missing")
	}
}

func TestSessionToken(t *testing.T) {
	tok1, hash1 := newSessionToken()
	tok2, _ := newSessionToken()
	if tok1 == tok2 {
		t.Error("two tokens are equal")
	}
	if len(tok1) != 43 { // 32 bytes in unpadded base64url
		t.Errorf("token length = %d, want 43", len(tok1))
	}
	if string(hashToken(tok1)) != string(hash1) {
		t.Error("hashToken(token) differs from the hash returned with it")
	}
	if strings.Contains(string(hash1), tok1) {
		t.Error("hash contains the token")
	}
}
