package user

import (
	"errors"
	"strings"
	"testing"
)

func TestRegisterRequestValidate(t *testing.T) {
	const okPass = "twelve chars"
	tests := []struct {
		name       string
		req        RegisterRequest
		wantFields []string // fields with an error; nil = valid
	}{
		{name: "valid", req: RegisterRequest{Email: "ana@example.md", Password: okPass}},
		{name: "valid, spaces around email", req: RegisterRequest{Email: "  Ana@Example.md ", Password: okPass}},
		{name: "valid, 12 non-ASCII characters", req: RegisterRequest{Email: "ana@example.md", Password: "ăîșțâăîșțâăî"}},
		{name: "empty", req: RegisterRequest{}, wantFields: []string{"email", "password"}},
		{name: "no @", req: RegisterRequest{Email: "ana.example.md", Password: okPass}, wantFields: []string{"email"}},
		{name: "display name", req: RegisterRequest{Email: "Ana <ana@example.md>", Password: okPass}, wantFields: []string{"email"}},
		{name: "email too long", req: RegisterRequest{Email: strings.Repeat("a", 250) + "@x.md", Password: okPass}, wantFields: []string{"email"}},
		{name: "password 11 chars", req: RegisterRequest{Email: "ana@example.md", Password: "eleven char"}, wantFields: []string{"password"}},
		{name: "password too long", req: RegisterRequest{Email: "ana@example.md", Password: strings.Repeat("p", 129)}, wantFields: []string{"password"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkFields(t, tt.req.Validate(), tt.wantFields)
		})
	}
}

func TestLoginRequestValidate(t *testing.T) {
	tests := []struct {
		name       string
		req        LoginRequest
		wantFields []string
	}{
		{name: "valid", req: LoginRequest{Email: "ana@example.md", Password: "short"}}, // no min length on login
		{name: "empty", req: LoginRequest{Email: "  "}, wantFields: []string{"email", "password"}},
		{name: "password too long", req: LoginRequest{Email: "a@b.md", Password: strings.Repeat("p", 129)}, wantFields: []string{"password"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkFields(t, tt.req.Validate(), tt.wantFields)
		})
	}
}

// checkFields asserts that err is nil (want empty) or a ValidationError for exactly want.
func checkFields(t *testing.T, err error, want []string) {
	t.Helper()
	if len(want) == 0 {
		if err != nil {
			t.Fatalf("Validate() = %v, want nil", err)
		}
		return
	}
	var verr ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("Validate() = %v, want ValidationError", err)
	}
	if len(verr) != len(want) {
		t.Errorf("fields = %v, want %v", verr, want)
	}
	for _, f := range want {
		if _, ok := verr[f]; !ok {
			t.Errorf("no error for field %q (got %v)", f, verr)
		}
	}
}
