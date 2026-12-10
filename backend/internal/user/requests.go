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
	Device   Device `json:"-"` // set by the handler from the request, never from the body
}

// Validate checks the request without changing it; the service normalizes the email.
func (r RegisterRequest) Validate() error {
	errs := ValidationError{}
	if msg := checkEmail(r.Email); msg != "" {
		errs["email"] = msg
	}
	if msg := checkNewPassword(r.Password); msg != "" {
		errs["password"] = msg
	}
	return errs.orNil()
}

// checkNewPassword returns "" for a password a user may choose (register, reset), otherwise
// a message.
func checkNewPassword(pw string) string {
	switch n := utf8.RuneCountInString(pw); {
	case n < minPasswordLen:
		return fmt.Sprintf("must be at least %d characters", minPasswordLen)
	case n > maxPasswordLen:
		return fmt.Sprintf("must be at most %d characters", maxPasswordLen)
	}
	return ""
}

// PasswordResetCodeRequest is the body of POST /api/auth/password-reset/send.
type PasswordResetCodeRequest struct {
	Email string `json:"email"`
}

func (r PasswordResetCodeRequest) Validate() error {
	if msg := checkEmail(r.Email); msg != "" {
		return ValidationError{"email": msg}
	}
	return nil
}

// ResetPasswordRequest is the body of POST /api/auth/password-reset: the emailed code and
// the new password.
type ResetPasswordRequest struct {
	Email    string `json:"email"`
	Code     string `json:"code"`
	Password string `json:"password"`
}

func (r ResetPasswordRequest) Validate() error {
	errs := ValidationError{}
	if msg := checkEmail(r.Email); msg != "" {
		errs["email"] = msg
	}
	if err := (VerifyCodeRequest{Code: r.Code}).Validate(); err != nil {
		errs["code"] = fmt.Sprintf("must be %d digits", codeDigits)
	}
	if msg := checkNewPassword(r.Password); msg != "" {
		errs["password"] = msg
	}
	return errs.orNil()
}

// LoginRequest is the body of POST /api/auth/login. Only presence and the length cap are
// checked: the length rules may change, and old passwords must still be able to log in.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Device   Device `json:"-"` // set by the handler from the request, never from the body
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

// VerifyCodeRequest is the body of POST /api/auth/verify-email and /api/auth/verify-phone.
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

// PhoneRequest is the body of POST /api/auth/verify-phone/send.
type PhoneRequest struct {
	Phone string `json:"phone"`
}

// Validate accepts a Moldovan mobile number (see normalizePhone).
func (r PhoneRequest) Validate() error {
	if _, ok := normalizePhone(r.Phone); !ok {
		return ValidationError{"phone": "must be a Moldovan mobile number, e.g. +373 69 123 456 or 069 123 456"}
	}
	return nil
}

// normalizePhone turns a Moldovan mobile number into E.164 (+373 and 8 digits), the form
// stored in users.phone. Spaces, dashes, dots and parentheses are ignored; the number may be
// written as +373…, 00373…, 373… or with the national 0 (0 69 123 456). Mobile numbers start
// with 6 or 7 after the country code; landlines (2…) can't receive SMS and are rejected.
func normalizePhone(s string) (string, bool) {
	digits := make([]byte, 0, len(s))
	for i, c := range []byte(s) {
		switch {
		case c >= '0' && c <= '9':
			digits = append(digits, c)
		case c == '+' && i == 0:
		case c == ' ', c == '-', c == '.', c == '(', c == ')':
		default:
			return "", false
		}
	}
	d := string(digits)
	plus := strings.HasPrefix(s, "+")
	switch {
	case plus && strings.HasPrefix(d, "373"):
		d = d[3:]
	case plus: // another country code
		return "", false
	case strings.HasPrefix(d, "00373"):
		d = d[5:]
	case strings.HasPrefix(d, "373") && len(d) == 11:
		d = d[3:]
	case strings.HasPrefix(d, "0") && len(d) == 9:
		d = d[1:]
	}
	if len(d) != 8 || (d[0] != '6' && d[0] != '7') {
		return "", false
	}
	return "+373" + d, true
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
