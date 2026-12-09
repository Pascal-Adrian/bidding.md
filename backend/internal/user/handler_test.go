package user

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
)

// newTestHandler returns a mux with the auth routes (no rate limits or global middleware:
// those are wired and tested in cmd/api).
func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	svc, _, _ := newTestService(&recordingPublisher{})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /register", h.Register)
	mux.HandleFunc("POST /login", h.Login)
	mux.HandleFunc("POST /logout", h.Logout)
	mux.Handle("GET /me", h.RequireAuth(http.HandlerFunc(h.Me)))
	mux.Handle("GET /whoami", h.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := auth.FromContext(r.Context())
		w.Write([]byte(fmt.Sprintf("%s %s %t", id.UserID, id.Role, id.Verified)))
	})))
	return mux
}

func do(t *testing.T, h http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookie {
			return c
		}
	}
	return nil
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body, err)
	}
	return body.Error.Code
}

// TestAuthFlow walks register → me → logout → me → login through the real handlers.
func TestAuthFlow(t *testing.T) {
	h := newTestHandler(t)
	const creds = `{"email":"Ana@Example.md","password":"correct horse battery"}`

	rec := do(t, h, http.MethodPost, "/register", creds, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: status = %d, body %s", rec.Code, rec.Body)
	}
	c := sessionCookie(rec)
	if c == nil || c.Value == "" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge <= 0 {
		t.Fatalf("register: session cookie = %+v; want HttpOnly, Secure, SameSite=Lax, Path=/, MaxAge > 0", c)
	}
	var u userResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || u.Email != "ana@example.md" || u.Role != RoleUser || u.EmailVerified {
		t.Errorf("register body = %s; want normalized email, role user, not verified", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "argon2") || strings.Contains(strings.ToLower(rec.Body.String()), "password") {
		t.Errorf("register body leaks the password or its hash: %s", rec.Body)
	}

	if rec := do(t, h, http.MethodGet, "/me", "", c); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), u.ID) {
		t.Errorf("me: status = %d, body %s; want 200 with user %s", rec.Code, rec.Body, u.ID)
	}
	if rec := do(t, h, http.MethodGet, "/whoami", "", c); rec.Body.String() != u.ID+" user false" {
		t.Errorf("auth.Identity = %q, want %q (not verified yet)", rec.Body, u.ID+" user false")
	}

	rec = do(t, h, http.MethodPost, "/logout", "", c)
	if cleared := sessionCookie(rec); rec.Code != http.StatusNoContent || cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("logout: status = %d, cookie %+v; want 204 and a deleting cookie", rec.Code, cleared)
	}
	if rec := do(t, h, http.MethodGet, "/me", "", c); rec.Code != http.StatusUnauthorized {
		t.Errorf("me after logout: status = %d, want 401", rec.Code)
	}

	rec = do(t, h, http.MethodPost, "/login", creds, nil)
	if rec.Code != http.StatusOK || sessionCookie(rec) == nil {
		t.Errorf("login: status = %d, cookie %v; want 200 with a session cookie", rec.Code, sessionCookie(rec))
	}
}

func TestAuthErrors(t *testing.T) {
	h := newTestHandler(t)
	if rec := do(t, h, http.MethodPost, "/register", `{"email":"ana@example.md","password":"correct horse battery"}`, nil); rec.Code != http.StatusCreated {
		t.Fatalf("setup register: status = %d", rec.Code)
	}

	tests := []struct {
		name       string
		path       string
		body       string
		cookie     *http.Cookie
		method     string
		wantStatus int
		wantCode   string
	}{
		{name: "duplicate email", path: "/register", body: `{"email":"ANA@example.md","password":"another password"}`, wantStatus: http.StatusConflict, wantCode: "email_taken"},
		{name: "invalid fields", path: "/register", body: `{"email":"nope","password":"short"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_failed"},
		{name: "unknown field", path: "/register", body: `{"email":"a@b.md","password":"correct horse battery","role":"admin"}`, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "not JSON", path: "/login", body: `email=ana`, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "wrong password", path: "/login", body: `{"email":"ana@example.md","password":"wrong horse battery"}`, wantStatus: http.StatusUnauthorized, wantCode: "invalid_credentials"},
		{name: "unknown email", path: "/login", body: `{"email":"ion@example.md","password":"correct horse battery"}`, wantStatus: http.StatusUnauthorized, wantCode: "invalid_credentials"},
		{name: "me with forged cookie", method: http.MethodGet, path: "/me", cookie: &http.Cookie{Name: SessionCookie, Value: "forged"}, wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodPost
			}
			rec := do(t, h, method, tt.path, tt.body, tt.cookie)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if code := errorCode(t, rec); code != tt.wantCode {
				t.Errorf("error code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

// TestSessionCookieSecureFlag checks that NewHandler's secureCookie decides the Secure flag
// on both the session cookie and the cookie that deletes it.
func TestSessionCookieSecureFlag(t *testing.T) {
	for _, secure := range []bool{true, false} {
		h := &Handler{secureCookie: secure}

		rec := httptest.NewRecorder()
		h.setSessionCookie(rec, Login{Token: "t", ExpiresAt: time.Now().Add(time.Hour)})
		if c := sessionCookie(rec); c == nil || c.Secure != secure {
			t.Errorf("secureCookie=%v: set cookie = %+v, want Secure=%v", secure, c, secure)
		}

		rec = httptest.NewRecorder()
		h.clearSessionCookie(rec)
		if c := sessionCookie(rec); c == nil || c.Secure != secure {
			t.Errorf("secureCookie=%v: clear cookie = %+v, want Secure=%v", secure, c, secure)
		}
	}
}

// TestSuspendedLoginAndOptionalAuth: a suspended user's login answers 403 account_suspended;
// OptionalAuth passes a valid session on as the identity and lets anything else through
// anonymous (a suspended user's old cookie included).
func TestSuspendedLoginAndOptionalAuth(t *testing.T) {
	svc, _, now := newTestService(&recordingPublisher{})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /register", h.Register)
	mux.HandleFunc("POST /login", h.Login)
	mux.Handle("GET /ws", h.OptionalAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := auth.FromContext(r.Context())
		fmt.Fprintf(w, "%t %s", ok, id.UserID)
	})))
	const creds = `{"email":"ana@example.md","password":"correct horse battery"}`
	rec := do(t, mux, http.MethodPost, "/register", creds, nil)
	c := sessionCookie(rec)
	var u userResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}

	if rec := do(t, mux, http.MethodGet, "/ws", "", c); rec.Body.String() != "true "+u.ID {
		t.Errorf("OptionalAuth with a session: %q", rec.Body)
	}
	if rec := do(t, mux, http.MethodGet, "/ws", "", nil); rec.Body.String() != "false " {
		t.Errorf("OptionalAuth without a cookie: %q", rec.Body)
	}
	if rec := do(t, mux, http.MethodGet, "/ws", "", &http.Cookie{Name: SessionCookie, Value: "forged"}); rec.Code != http.StatusOK || rec.Body.String() != "false " {
		t.Errorf("OptionalAuth with a forged cookie: %d %q", rec.Code, rec.Body)
	}

	if err := svc.Suspend(context.Background(), u.ID, now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, mux, http.MethodGet, "/ws", "", c); rec.Body.String() != "false " {
		t.Errorf("OptionalAuth after the suspension: %q", rec.Body)
	}
	rec = do(t, mux, http.MethodPost, "/login", creds, nil)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "account_suspended" || sessionCookie(rec) != nil {
		t.Errorf("suspended login: %d %s", rec.Code, rec.Body)
	}
}
