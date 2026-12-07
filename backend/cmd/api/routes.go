package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httplog/v3"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/config"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
)

// routerDeps are the handlers and services the routes need; main builds them.
type routerDeps struct {
	DB      httpx.Pinger     // /api/health; the *pgxpool.Pool in production
	Users   *user.Handler    // /api/auth/*
	Catalog *catalog.Handler // /api/categories
}

// Per-IP limits on endpoints that guessing or spam would target (in-memory, per process).
// Verification and password reset limits are below.
const (
	registerLimit  = 5 // per registerWindow
	registerWindow = time.Hour
	loginLimit     = 10 // per loginWindow
	loginWindow    = time.Minute
)

// Limits on verification codes, per client IP and per logged-in user. The IP limit runs
// before RequireAuth, so unauthenticated floods are cut off before any database lookup.
const (
	sendCodeIPLimit    = 10 // codes sent per hour per IP
	sendCodeIPWindow   = time.Hour
	sendCodeUserLimit  = 3 // codes sent per 10 minutes per user
	sendCodeUserWindow = 10 * time.Minute
	checkCodeIPLimit   = 30 // guesses per 10 minutes per IP
	checkCodeUserLimit = 10 // guesses per 10 minutes per user (each code also dies after 5)
	checkCodeWindow    = 10 * time.Minute
	// An SMS costs money and can be used to spam someone's phone, so sending is tighter:
	// 3 per day per user (and the same per-IP limit as email). Checking uses the limits above.
	sendSMSUserLimit  = 3
	sendSMSUserWindow = 24 * time.Hour
)

// Password reset has no session, so instead of per user it is limited per email (the key the
// handler reads from the body), with the same budgets as email verification: sending 3 per
// 10 minutes and guessing 10 per 10 minutes per email, and the per-IP limits above. Unknown
// emails are counted too, so a 429 doesn't reveal whether an account exists.
const (
	resetSendEmailLimit  = sendCodeUserLimit
	resetSendEmailWindow = sendCodeUserWindow
	resetCheckEmailLimit = checkCodeUserLimit
)

// newRouter builds the HTTP handler with global middleware and all routes.
//
// Each middleware is a Decorator: a func(http.Handler) http.Handler that wraps the handler
// registered after it and has the same interface. The first one registered is the outermost:
// a request passes through them top to bottom, the response comes back bottom to top.
//
//  1. RequestID: puts an ID in the context (keeps X-Request-Id if the proxy sent one).
//  2. ClientIPFromXFF: puts the client IP in the context. X-Forwarded-For is only believed
//     for hops inside cfg.TrustedProxies (Caddy), so a client can't choose its IP; a client
//     connecting directly gets its TCP address. r.RemoteAddr is never changed.
//  3. httplog: one log line per request (level by status: 5xx error, 4xx warn) and panic
//     recovery (500 + stack trace in the log). It needs 1 and 2 to be outside it, and it
//     wraps everything below, so a panic anywhere further in is caught and logged.
//  4. ExposeRequestID: echoes the ID in the response and adds it to httplog's line. Inside
//     httplog (it writes to httplog's context) and before any handler writes headers.
//  5. SecurityHeaders: set before the handler runs, so they are on every response.
//  6. CORS (only when CORS_ALLOWED_ORIGINS is set): before routing, so a preflight OPTIONS
//     is answered instead of becoming a 405.
//
// Timeout wraps only /api: a WebSocket route (/ws, later) must never get a deadline.
func newRouter(logger *slog.Logger, cfg config.Config, deps routerDeps) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.ClientIPFromXFF(cfg.TrustedProxies...)) // config.Validate checks the CIDRs
	r.Use(httplog.RequestLogger(logger, &httplog.Options{
		Level:         slog.LevelInfo,
		Schema:        httplog.SchemaECS.Concise(!cfg.IsProduction()), // short lines in dev
		RecoverPanics: true,
	}))
	r.Use(httpx.ExposeRequestID)
	r.Use(httpx.SecurityHeaders)
	// The SPA is same-origin (served by this binary, or through the Vite proxy in dev), so CORS
	// is only switched on for extra origins. It must stay off for an empty list: go-chi/cors
	// treats an empty AllowedOrigins as "*".
	if len(cfg.CORSAllowedOrigins) > 0 {
		r.Use(corsMiddleware(cfg.CORSAllowedOrigins))
	}

	// Every API route lives under /api; the rest of the URL space is for the SPA
	// (served by this binary in production).
	r.Route("/api", func(r chi.Router) {
		// Below the server's WriteTimeout (15s), so the client gets a 504 instead of a cut
		// connection. Handlers must pass r.Context() to the database for it to take effect.
		r.Use(middleware.Timeout(10 * time.Second))
		r.Get("/health", httpx.Health(deps.DB, 2*time.Second))
		r.Get("/categories", deps.Catalog.Categories) // public, read-only

		r.Route("/auth", func(r chi.Router) {
			// JSON only: a cross-site HTML form can't send application/json without a CORS
			// preflight, which adds a CSRF guard on top of the SameSite=Lax cookie.
			r.Use(middleware.AllowContentType("application/json"))
			r.With(httpx.LimitByClientIP(registerLimit, registerWindow)).Post("/register", deps.Users.Register)
			r.With(httpx.LimitByClientIP(loginLimit, loginWindow)).Post("/login", deps.Users.Login)
			r.Post("/logout", deps.Users.Logout)
			r.With(deps.Users.RequireAuth).Get("/me", deps.Users.Me)
			r.With(
				httpx.LimitByClientIP(sendCodeIPLimit, sendCodeIPWindow),
				deps.Users.RequireAuth,
				auth.LimitByUser(sendCodeUserLimit, sendCodeUserWindow),
			).Post("/verify-email/send", deps.Users.SendEmailCode)
			r.With(
				httpx.LimitByClientIP(checkCodeIPLimit, checkCodeWindow),
				deps.Users.RequireAuth,
				auth.LimitByUser(checkCodeUserLimit, checkCodeWindow),
			).Post("/verify-email", deps.Users.VerifyEmail)
			r.With(
				httpx.LimitByClientIP(sendCodeIPLimit, sendCodeIPWindow),
				deps.Users.RequireAuth,
				auth.LimitByUser(sendSMSUserLimit, sendSMSUserWindow),
			).Post("/verify-phone/send", deps.Users.SendPhoneCode)
			r.With(
				httpx.LimitByClientIP(checkCodeIPLimit, checkCodeWindow),
				deps.Users.RequireAuth,
				auth.LimitByUser(checkCodeUserLimit, checkCodeWindow),
			).Post("/verify-phone", deps.Users.VerifyPhone)
			r.With(httpx.LimitByClientIP(sendCodeIPLimit, sendCodeIPWindow)).Post("/password-reset/send",
				deps.Users.RequestPasswordReset(httpx.NewKeyLimiter(resetSendEmailLimit, resetSendEmailWindow)))
			r.With(httpx.LimitByClientIP(checkCodeIPLimit, checkCodeWindow)).Post("/password-reset",
				deps.Users.ResetPassword(httpx.NewKeyLimiter(resetCheckEmailLimit, checkCodeWindow)))
		})
	})

	return r
}

// corsMiddleware allows browser calls from exactly the given origins, with the session cookie.
// Preflight requests (OPTIONS) are answered by the middleware and never reach a route.
func corsMiddleware(origins []string) func(http.Handler) http.Handler {
	return cors.Handler(cors.Options{
		AllowedOrigins:   origins, // exact origins; config rejects "*" (not allowed with cookies)
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		AllowedHeaders:   []string{"Content-Type"},
		AllowCredentials: true,
		MaxAge:           int((10 * time.Minute).Seconds()), // browsers cache the preflight answer
	})
}
