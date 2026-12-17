package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httplog/v3"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/admin"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/messaging"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/notification"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/config"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/search"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
)

// routerDeps are the handlers and services the routes need; main builds them.
type routerDeps struct {
	DB            httpx.Pinger          // /api/health; the *pgxpool.Pool in production
	Users         *user.Handler         // /api/auth/*; RequireAuth for the other protected routes
	Account       *user.AccountHandler  // /api/me/* (profile, photo, switches, password, devices, watchlist writes)
	Catalog       *catalog.Handler      // /api/categories, listing delete/submit/photos, /api/admin/listings
	Admin         *admin.Handler        // /api/admin/review-queue, deals, users, events
	Vehicles      *vehicle.Handler      // /api/listings (car listing create, read, update)
	Search        *search.Handler       // /api/search
	Bidding       *bidding.Handler      // /api/auctions/{auctionID}/bids, /buy-now
	Auctions      *auction.Handler      // /api/auctions/{auctionID}/deal/*
	Messaging     *messaging.Handler    // /api/threads/*, /api/admin/threads/*
	Notifications *notification.Handler // /api/notifications
	Media         http.Handler          // /media/* (uploaded photos from local disk storage)
	WS            http.Handler          // GET /ws (live auction updates); the *ws.Hub in production
	Rates         http.Handler          // GET /api/rates (official exchange rates)
	Checkout      *checkout.Handler     // /api/auctions/{auctionID}/order, /api/orders/*, /api/payments/{provider}/webhook
	// DevPayments plays the customer at the mock payment providers
	// (POST /api/dev/payments/{provider}/{ref}/complete). Nil in production: not registered.
	DevPayments http.Handler
	// Dev is the development-only test hooks under /api/dev (latest SMS, make admin, move an
	// auction's deadline to now). Nil in production: not registered.
	Dev *devHandler
	// SEO: GET /sitemap.xml and GET /robots.txt (always), and the built SPA (WEB_DIR) for every
	// other URL, with the page's meta tags. Web is nil when WEB_DIR is empty (Vite serves the app).
	Sitemap http.Handler
	Robots  http.Handler
	Web     http.Handler
}

// mediaURLPrefix is where uploaded files are served; storage.LocalDisk builds URLs with it.
const mediaURLPrefix = "/media"

// bnmTimeout bounds one request to BNM's exchange-rate service, below apiTimeout so a slow BNM
// still leaves time to answer from the cache or with a 503.
const bnmTimeout = 5 * time.Second

// apiTimeout bounds every /api request except photo uploads (catalog.UploadTimeout). Below
// the server's WriteTimeout (15 s), so the client gets a 504 instead of a cut connection.
// Handlers must pass r.Context() to the database for it to take effect.
const apiTimeout = 10 * time.Second

// Per-IP limit on opening WebSockets. A browser opens one per tab and reopens it after a
// drop (with backoff), so this only stops a script from opening sockets in a loop. High,
// because many users can share one IP (carrier-grade NAT on mobile, campus networks) and
// they all reconnect at once after a deploy closes their sockets.
const (
	wsConnectLimit  = 300
	wsConnectWindow = time.Minute
)

// Per-user limit on VIN lookups: a real provider charges per lookup.
const (
	vinUserLimit  = 30
	vinUserWindow = time.Hour
)

// Per-user limit on photo uploads, so a script can't fill the disk.
const (
	uploadUserLimit  = 100
	uploadUserWindow = time.Hour
)

// Per-user limits on bids (go-chi/httprate, in memory, keyed by the session's user ID). Both
// placing and retracting take the auction's row lock, so both are limited, each with its own
// budget. Placing: far above what a person types in a bidding war (a bid every 3 s, all
// minute). Retracting is rare (own bids only, until an hour before the end).
const (
	bidUserLimit     = 20
	retractUserLimit = 5
	buyNowUserLimit  = 5
	bidUserWindow    = time.Minute
)

// Messages per user in deal threads (httprate, per user ID): a real conversation stays well
// below; a script flooding the other party doesn't.
const (
	messageLimit  = 30
	messageWindow = time.Minute

	// Password changes and account deletion check the current password: limited per user so a
	// stolen session can't guess it. Profile photos are re-encoded (CPU), so limited too.
	passwordUserLimit  = 5
	passwordUserWindow = 15 * time.Minute
	avatarUserLimit    = 20
	avatarUserWindow   = time.Hour
)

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
// Timeout wraps the /api routes in groups (apiTimeout; photo uploads catalog.UploadTimeout), so
// each route gets exactly one deadline. /ws is outside them: a live auction socket stays open
// for as long as the page does, and a Timeout would cut it.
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
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(apiTimeout))
			r.Get("/health", httpx.Health(deps.DB, 2*time.Second))
			r.Get("/categories", deps.Catalog.Categories)                      // public, read-only
			r.With(deps.Users.OptionalAuth).Get("/search", deps.Search.Search) // public; marks the caller's watched cards
			r.Get("/auctions/{auctionID}", deps.Search.Auction)                // public auction page, read-only
			r.Get("/rates", deps.Rates.ServeHTTP)                              // public: official exchange rates
			authRoutes(r, deps)
			adminRoutes(r, deps)
			bidRoutes(r, deps)
			notificationRoutes(r, deps)
			checkoutRoutes(r, deps)
			dealRoutes(r, deps)
			threadRoutes(r, deps)
		})
		listingRoutes(r, deps)
		meRoutes(r, deps)
		if deps.Dev != nil {
			devRoutes(r, deps.Dev)
		}
	})

	// Live auction updates. Outside /api and its Timeout groups (see above). Public: anyone
	// may watch an auction; the hub only accepts this site's origin (and CORS_ALLOWED_ORIGINS).
	// OptionalAuth: anyone may watch auctions; private thread topics need the caller.
	r.With(httpx.LimitByClientIP(wsConnectLimit, wsConnectWindow), deps.Users.OptionalAuth).Get("/ws", deps.WS.ServeHTTP)

	// Uploaded photos. Outside /api: static files, cached by browsers, no API timeout.
	r.Handle(mediaURLPrefix+"/*", http.StripPrefix(mediaURLPrefix, deps.Media))

	// Search engines and link previews. The SPA catch-all comes last: chi tries /api, /ws and
	// /media first (more specific), so an unknown /api/… path stays a JSON-less 404 of the API.
	r.Group(func(r chi.Router) {
		r.Use(middleware.Timeout(apiTimeout))
		r.Get("/sitemap.xml", deps.Sitemap.ServeHTTP)
		r.Get("/robots.txt", deps.Robots.ServeHTTP)
		if deps.Web != nil {
			r.Handle("/*", deps.Web)
		}
	})

	return r
}

// authRoutes registers /api/auth/*.
func authRoutes(r chi.Router, deps routerDeps) {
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
}

// listingRoutes registers the seller's /api/listings/*. Car-specific endpoints (create, read,
// update) are vehicle's; delete, submit and photos are catalog's (the same for every listing
// type). The routes are registered with full patterns rather than nested r.Route calls,
// because the upload route needs its own, longer timeout and chi can't mount
// /{listingID} twice.
func listingRoutes(r chi.Router, deps routerDeps) {
	jsonOnly := middleware.AllowContentType("application/json")
	r.Route("/listings", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth)
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(apiTimeout))
			r.With(jsonOnly).Post("/", deps.Vehicles.Create)
			r.With(jsonOnly, auth.LimitByUser(vinUserLimit, vinUserWindow)).Post("/vin", deps.Vehicles.DecodeVIN)
			r.Get("/mine", deps.Vehicles.ListMine)
			r.Get("/{listingID}", deps.Vehicles.Get)
			r.With(jsonOnly).Put("/{listingID}", deps.Vehicles.Update)
			r.Delete("/{listingID}", deps.Catalog.DeleteListing)
			r.Post("/{listingID}/submit", deps.Catalog.SubmitListing)
			r.Post("/{listingID}/relist", deps.Vehicles.Relist)
			r.With(jsonOnly).Put("/{listingID}/photos/order", deps.Catalog.ReorderPhotos)
			r.Delete("/{listingID}/photos/{photoID}", deps.Catalog.DeletePhoto)
		})
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(catalog.UploadTimeout))
			r.With(
				middleware.AllowContentType("multipart/form-data"),
				auth.LimitByUser(uploadUserLimit, uploadUserWindow),
			).Post("/{listingID}/photos", deps.Catalog.UploadPhoto)
		})
	})
}

// meRoutes registers /api/me/*: the caller's account (Settings) and My activity.
func meRoutes(r chi.Router, deps routerDeps) {
	jsonOnly := middleware.AllowContentType("application/json")
	r.Route("/me", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth)
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(apiTimeout))
			r.Get("/", deps.Account.Get)
			r.With(jsonOnly, auth.LimitByUser(passwordUserLimit, passwordUserWindow)).Delete("/", deps.Account.Delete)
			r.With(jsonOnly).Patch("/profile", deps.Account.UpdateProfile)
			r.Delete("/avatar", deps.Account.RemoveAvatar)
			r.With(jsonOnly).Put("/notifications", deps.Account.UpdateNotifications)
			r.With(jsonOnly, auth.LimitByUser(passwordUserLimit, passwordUserWindow)).Post("/password", deps.Account.ChangePassword)
			r.Get("/sessions", deps.Account.Sessions)
			r.Post("/sessions/sign-out-others", deps.Account.SignOutOthers)
			r.Delete("/sessions/{sessionID}", deps.Account.SignOut)
			r.Get("/bids", deps.Search.MyBids)
			r.Get("/cars", deps.Search.MyCars)
			r.Get("/watchlist", deps.Search.Watchlist)
			r.Put("/watchlist/{listingID}", deps.Account.Watch)
			r.Delete("/watchlist/{listingID}", deps.Account.Unwatch)
		})
		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(catalog.UploadTimeout))
			r.With(
				middleware.AllowContentType("multipart/form-data"),
				auth.LimitByUser(avatarUserLimit, avatarUserWindow),
			).Put("/avatar", deps.Account.SetAvatar)
		})
	})
}

// bidRoutes registers /api/auctions/{auctionID}/bids and …/buy-now. The history is public (OptionalAuth: a
// logged-in caller's own bids are marked); placing and retracting need RequireAuth and are
// limited per user ID (the limits run after RequireAuth, which puts the ID in the context).
func bidRoutes(r chi.Router, deps routerDeps) {
	r.Route("/auctions/{auctionID}/bids", func(r chi.Router) {
		r.With(deps.Users.OptionalAuth).Get("/", deps.Bidding.History)
		r.Group(func(r chi.Router) {
			r.Use(deps.Users.RequireAuth)
			r.With(
				middleware.AllowContentType("application/json"),
				auth.LimitByUser(bidUserLimit, bidUserWindow),
			).Post("/", deps.Bidding.PlaceBid)
			r.With(auth.LimitByUser(retractUserLimit, bidUserWindow)).Delete("/{bidID}", deps.Bidding.RetractBid)
		})
	})
	r.With(deps.Users.RequireAuth, auth.LimitByUser(buyNowUserLimit, bidUserWindow)).
		Post("/auctions/{auctionID}/buy-now", deps.Bidding.BuyNow)
}

// checkoutRoutes registers the post-auction checkout (buyer and seller of the order only) and
// the payment providers' webhook. The webhook is public: the provider calls it, and the
// signature its verifier checks is the authentication.
func checkoutRoutes(r chi.Router, deps routerDeps) {
	jsonOnly := middleware.AllowContentType("application/json")
	r.With(deps.Users.RequireAuth).Get("/auctions/{auctionID}/order", deps.Checkout.Order)
	r.Route("/orders/{orderID}", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth)
		r.With(jsonOnly).Post("/fee", deps.Checkout.PayFee)
		r.With(jsonOnly).Put("/steps/{step}", deps.Checkout.SetStep)
		r.Post("/confirm", deps.Checkout.Confirm)
		r.Post("/back-out", deps.Checkout.BackOut)
	})
	r.Post("/payments/{provider}/webhook", deps.Checkout.Webhook)
	if deps.DevPayments != nil {
		r.With(jsonOnly).Post("/dev/payments/{provider}/{ref}/complete", deps.DevPayments.ServeHTTP)
	}
}

// threadRoutes registers deal messaging. Every route needs a session; the service lets only
// the thread's parties and moderators in (403 for anyone else). Posting is limited per user.
func threadRoutes(r chi.Router, deps routerDeps) {
	jsonOnly := middleware.AllowContentType("application/json")
	r.Route("/threads", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth)
		r.Get("/", deps.Messaging.Threads)
		r.Get("/{threadID}", deps.Messaging.Thread)
		r.With(jsonOnly, auth.LimitByUser(messageLimit, messageWindow)).Post("/{threadID}/messages", deps.Messaging.Post)
		r.With(jsonOnly).Post("/{threadID}/messages/{messageID}/report", deps.Messaging.Report)
	})
	r.Route("/admin/threads", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth, auth.RequireRole(auth.RoleAdmin))
		r.Get("/", deps.Messaging.AllThreads)
		r.With(jsonOnly).Post("/{threadID}/actions", deps.Messaging.Act)
	})
}

// dealRoutes registers the deal after bidding: the negotiation and the second-chance offer
// (their parties only; the service checks who may do what).
func dealRoutes(r chi.Router, deps routerDeps) {
	r.Route("/auctions/{auctionID}/deal", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth)
		r.Get("/", deps.Auctions.Deal)
		r.With(middleware.AllowContentType("application/json")).Post("/offer", deps.Auctions.Offer)
		r.Post("/accept", deps.Auctions.Accept)
		r.Post("/decline", deps.Auctions.Decline)
	})
}

// notificationRoutes registers /api/notifications (logged-in users, their own only).
func notificationRoutes(r chi.Router, deps routerDeps) {
	r.Route("/notifications", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth)
		r.Get("/", deps.Notifications.List)
		r.Post("/read-all", deps.Notifications.MarkAllRead)
		r.Post("/{notificationID}/read", deps.Notifications.MarkRead)
	})
}

// adminRoutes registers /api/admin/* (admins only): catalog's review actions and the admin
// module's screens (deal threads and moderator actions are in threadRoutes).
func adminRoutes(r chi.Router, deps routerDeps) {
	jsonOnly := middleware.AllowContentType("application/json")
	r.Route("/admin/listings", func(r chi.Router) {
		r.Use(deps.Users.RequireAuth, auth.RequireRole(auth.RoleAdmin))
		r.Get("/", deps.Catalog.ReviewQueue)
		r.Post("/{listingID}/approve", deps.Catalog.Approve)
		r.With(jsonOnly).Post("/{listingID}/reject", deps.Catalog.Reject)
	})
	r.Group(func(r chi.Router) {
		r.Use(deps.Users.RequireAuth, auth.RequireRole(auth.RoleAdmin))
		r.Get("/admin/review-queue", deps.Admin.ReviewQueue)
		r.Get("/admin/deals", deps.Admin.Deals)
		r.Get("/admin/deals/{threadID}/reports", deps.Admin.DealReports)
		r.Get("/admin/users", deps.Admin.Users)
		r.With(jsonOnly).Post("/admin/users/{userID}/suspend", deps.Admin.Suspend)
		r.Post("/admin/users/{userID}/reactivate", deps.Admin.Reactivate)
		r.Get("/admin/events", deps.Admin.Events)
	})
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
