package user

import (
	"fmt"
	"maps"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"
)

// Password length limits, in characters. No composition rules (digits, symbols…): NIST
// SP 800-63B recommends length over complexity. The maximum bounds argon2's work per request.
const (
	minPasswordLen = 12
	maxPasswordLen = 128
	maxEmailLen    = 254 // longest address that fits in SMTP's forward path
)

// RegisterRequest is the body of POST /api/auth/register.
type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Validate checks the request without changing it; the service normalizes the email.
func (r RegisterRequest) Validate() error {
	errs := ValidationError{}
	if msg := checkEmail(r.Email); msg != "" {
		errs["email"] = msg
	}
	switch n := utf8.RuneCountInString(r.Password); {
	case n < minPasswordLen:
		errs["password"] = fmt.Sprintf("must be at least %d characters", minPasswordLen)
	case n > maxPasswordLen:
		errs["password"] = fmt.Sprintf("must be at most %d characters", maxPasswordLen)
	}
	return errs.orNil()
}

// LoginRequest is the body of POST /api/auth/login. Only presence and the length cap are
// checked: the length rules may change, and old passwords must still be able to log in.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (r LoginRequest) Validate() error {
	errs := ValidationError{}
	if strings.TrimSpace(r.Email) == "" {
		errs["email"] = "is required"
	}
	switch {
	case r.Password == "":
		errs["password"] = "is required"
	case utf8.RuneCountInString(r.Password) > maxPasswordLen:
		errs["password"] = fmt.Sprintf("must be at most %d characters", maxPasswordLen)
	}
	return errs.orNil()
}

// VerifyCodeRequest is the body of POST /api/auth/verify-email (and, later, verify-phone).
type VerifyCodeRequest struct {
	Code string `json:"code"`
}

// Validate requires exactly codeDigits ASCII digits; spaces around them are not trimmed, the
// frontend sends what the user typed into a digits-only input.
func (r VerifyCodeRequest) Validate() error {
	ok := len(r.Code) == codeDigits
	for _, c := range []byte(r.Code) {
		ok = ok && c >= '0' && c <= '9'
	}
	if !ok {
		return ValidationError{"code": fmt.Sprintf("must be %d digits", codeDigits)}
	}
	return nil
}

// ValidationError maps a JSON field name to what is wrong with it. HTTP turns it into 422.
type ValidationError map[string]string

func (e ValidationError) Error() string {
	var b strings.Builder
	b.WriteString("user: invalid request:")
	for _, field := range slices.Sorted(maps.Keys(e)) { // sorted, so the message is stable
		fmt.Fprintf(&b, " %s %s;", field, e[field])
	}
	return b.String()
}

// orNil returns nil for an empty map, so callers can write `return errs.orNil()`.
// (Returning an empty ValidationError as error would be a non-nil error.)
func (e ValidationError) orNil() error {
	if len(e) == 0 {
		return nil
	}
	return e
}

// checkEmail returns "" for a plain address like ana@example.md, otherwise a message.
// Whether the address really exists is checked later by email verification.
func checkEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return "is required"
	}
	if len(email) > maxEmailLen {
		return fmt.Sprintf("must be at most %d characters", maxEmailLen)
	}
	// ParseAddress also accepts `Ana <ana@example.md>`; requiring the result to equal the
	// input rejects display names and comments.
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "must be a valid email address"
	}
	return ""
}

// normalizeEmail is the form stored in users.email (the column requires lower-case).
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
