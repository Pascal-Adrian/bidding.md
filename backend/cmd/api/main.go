// Command api runs the bidding.md HTTP backend.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/admin"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/checkout"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/live"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/messaging"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/notification"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/maib"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/mia"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/payment/paynet"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/config"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/mail"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money/bnm"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/sms"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/spa"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/ws"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/search"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle/vinmock"
)

// drainGrace is how long the WebSockets and the event bus get to finish when the HTTP
// shutdown has already used up SHUTDOWN_TIMEOUT.
const drainGrace = 5 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}

// run wires the application and blocks until ctx is cancelled (SIGINT/SIGTERM)
// or the server fails. It returns after a graceful shutdown.
func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := newLogger(cfg)
	slog.SetDefault(logger)

	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close() // runs after the HTTP server has drained, so in-flight queries finish first
	logger.Info("connected to database")

	// Modules publish and subscribe through the bus.
	bus := eventbus.New(logger, eventbus.DefaultBufferSize)

	mailer := mail.NewSMTPSender(cfg.SMTPAddr, cfg.MailFrom)
	// No SMS provider yet: the mock logs each message (and its code) instead of sending it.
	// In development the outbox also keeps the last message per number for GET /api/dev/sms/latest.
	var smsSender sms.Sender = sms.NewLogSender(logger)
	var smsOutbox *sms.Outbox
	if cfg.IsProduction() {
		logger.Warn("SMS sender is the logging mock: phone codes are written to the log, not sent")
	} else {
		smsOutbox = sms.NewOutbox(smsSender)
		smsSender = smsOutbox
	}
	users := user.NewService(user.NewPostgresRepository(pool), bus, mailer, smsSender, logger)
	if err := users.SubscribeVerification(bus); err != nil {
		return err
	}
	if err := users.SubscribePasswordReset(bus); err != nil {
		return err
	}

	// Listing photos on local disk, served by this binary at /media (S3 later, same interface).
	media, err := storage.NewLocalDisk(cfg.MediaDir, mediaURLPrefix)
	if err != nil {
		return err
	}
	// Official exchange rates: the BNM adapter behind the caching proxy. GET /api/rates and
	// checkout ask it directly; saving listings and the bid limit convert with the snapshot,
	// which RatesJob keeps current, so they never wait for BNM.
	rates := money.NewCachedRates(bnm.NewAdapter(cfg.BNMURL, &http.Client{Timeout: bnmTimeout}), cfg.RatesTTL)
	snapshot := &money.SnapshotRates{}
	listings := catalog.NewPostgresRepository(pool, snapshot)
	catalogSvc := catalog.NewService(listings, media, bus, logger)
	// No VIN provider yet: the mock adapter answers for a few sample VINs.
	vehicles := vehicle.NewService(vinmock.NewAdapter(vinmock.NewClient()), vehicle.NewPostgresRepository(pool, carListingStore(snapshot)), catalogSvc)
	accounts := user.NewAccountService(users, user.NewPostgresRepository(pool), media)
	// Admin: the moderation screens' read side, suspend/reactivate through the user module,
	// and the event log, which subscribes to every event (SubscribeEvery). Nothing publishes
	// before the server and the timed jobs start, so it sees every event.
	admins := admin.NewService(admin.NewPostgresRepository(pool), users, media, bus, logger)
	if err := admins.SubscribeEventLog(bus); err != nil {
		return err
	}

	// Auctions: created on ListingApproved, started and ended by the scheduler. When one ends,
	// the bidding repository reports its high bid. Bids are commands run by the bidding service under
	// the auction's row lock.
	bidRepo := bidding.NewPostgresRepository(pool)
	auctions := auction.NewService(auction.NewPostgresRepository(pool), bidRepo, bus, logger)
	if err := auctions.SubscribeListingApproved(bus); err != nil {
		return err
	}
	vehicles.WithAuctions(relistAuctions{auctions}) // Relist moves the old auction to Relisted
	increments := bidding.DefaultIncrementSchedule()
	bids := bidding.NewService(auctions, bidRepo,
		bidding.DefaultChain(increments, snapshot), bidding.BuyNowChain(snapshot), increments, bus, logger)
	// Deal messaging: a thread per finished auction and buyer (opened from auction events);
	// moderators' actions go through the auction State machine and the user module.
	messages := messaging.NewService(messaging.NewPostgresRepository(pool), auctions, users, bus, logger)
	if err := messages.Subscribe(bus); err != nil {
		return err
	}

	// Live updates: the hub serves GET /ws; live pushes auction events into it (public
	// topics), messaging pushes new messages (private thread topics, checked against the
	// caller set by OptionalAuth on /ws). Subscribed before notification, so live updates are
	// queued first for the events both receive. KeepOpen closes a logged-in connection once
	// its session ends (logout, suspension), so it stops getting private thread messages; the
	// hub also asks AllowTopic again on every ping and drops a thread topic the user may no
	// longer see (admin role revoked).
	hub, err := ws.NewHub(logger, ws.Options{
		AllowTopic: func(ctx context.Context, topic string) bool {
			return live.AllowTopic(ctx, topic) || messages.AllowTopic(ctx, topic)
		},
		KeepOpen: func(ctx context.Context) bool {
			if _, loggedIn := auth.FromContext(ctx); !loggedIn {
				return true // anonymous: public topics only, nothing to end
			}
			_, ok := auth.Recheck(ctx)
			return ok
		},
		OriginPatterns: cfg.CORSAllowedOrigins,
	})
	if err != nil {
		return err
	}
	if err := live.Subscribe(bus, hub); err != nil {
		return err
	}
	if err := messaging.Push(bus, hub); err != nil {
		return err
	}

	// In-app notifications for outbid, won, sold, reserve not met and second-chance offers.
	notifications := notification.NewService(notification.NewPostgresRepository(pool), logger)
	if err := notifications.Subscribe(bus); err != nil {
		return err
	}

	// Payment providers: all three families are mocks for now. They sign their webhooks with a
	// secret made at startup, which the in-process mock clients share with their verifiers.
	paymentSecret := make([]byte, 32)
	if _, err := rand.Read(paymentSecret); err != nil {
		return fmt.Errorf("payment secret: %w", err)
	}
	maibClient, paynetClient, miaClient := maib.NewClient(paymentSecret), paynet.NewClient(paymentSecret), mia.NewClient(paymentSecret)
	payments := payment.NewProviders(maib.NewFactory(maibClient, paymentSecret),
		paynet.NewFactory(paynetClient, paymentSecret), mia.NewFactory(miaClient, paymentSecret))
	if cfg.IsProduction() {
		logger.Warn("payment providers are mocks: buyer fees are not really charged")
	}

	// Checkout: an order for every won auction (AuctionWon), the buyer fee, contacts and the
	// sale checklist, all behind the facade; both confirmations sell the auction.
	orders := checkout.NewPostgresRepository(pool)
	checkoutFacade := checkout.NewCheckoutFacade(orders, catalogSvc,
		money.NewConverter(rates), payments, auctions, logger)
	if err := checkoutFacade.Subscribe(bus); err != nil {
		return err
	}
	var devPaymentsHandler http.Handler
	if !cfg.IsProduction() {
		devPaymentsHandler = devPayments(map[payment.Provider]paymentCompleter{
			payment.MAIB: maibClient.Complete, payment.Paynet: paynetClient.Complete, payment.MIA: miaClient.Complete,
		}, checkoutFacade, logger)
	}

	// Start the timed jobs only once every subscriber is registered: their first sweep fires
	// what came due while the server was down, and the bus drops events nobody has subscribed
	// to yet (an auction that ended during a restart would notify no one). The auction
	// scheduler starts and ends auctions and expires deals; the overdue job reports deals not
	// completed within 7 days (DealOverdue). The scheduler and the two recovery jobs also redo the
	// work of events lost in a crash (ADR 0016).
	schedulerCtx, cancelScheduler := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	jobs.Go(func() { auction.NewScheduler(auctions, auction.DefaultSweepInterval, logger).Run(schedulerCtx) })
	jobs.Go(func() {
		checkout.NewOverdueJob(orders, bus, checkout.DefaultOverdueInterval, logger).Run(schedulerCtx)
	})
	jobs.Go(func() {
		checkout.NewRecoveryJob(checkoutFacade, auctions, checkout.DefaultRecoveryInterval).Run(schedulerCtx)
	})
	jobs.Go(func() {
		checkout.NewRefundJob(checkoutFacade, checkout.DefaultRefundInterval).Run(schedulerCtx)
	})
	jobs.Go(func() {
		messaging.NewRecoveryJob(messages, auctions, checkoutFacade, messaging.DefaultRecoveryInterval).Run(schedulerCtx)
	})
	// Runs at once, so it also warms the rates cache before the first visitor.
	jobs.Go(func() {
		catalog.NewRatesJob(rates, snapshot, listings, catalog.DefaultRatesInterval, logger).Run(schedulerCtx)
	})
	// Stops the jobs and waits for a transition in flight. Called before the bus drains;
	// deferred too, so an early return still stops them before the pool closes.
	stopScheduler := sync.OnceFunc(func() {
		cancelScheduler()
		jobs.Wait()
	})
	defer stopScheduler()

	usersHandler := user.NewHandler(users, logger, cfg.IsProduction())
	searchSvc := search.NewService(search.NewPostgresRepository(pool), media)
	var dev *devHandler
	if !cfg.IsProduction() {
		dev = &devHandler{sms: smsOutbox, users: users, auctions: auctions, logger: logger}
	}
	// The built SPA, when WEB_DIR is set (production; the stack e2e tests). Without it, Vite
	// serves the app in development and only /api, /ws, /media and the SEO files are here.
	var web http.Handler
	if cfg.WebDir != "" {
		app, err := spa.New(cfg.WebDir, cfg.PublicURL, siteMeta, pageMeta(searchSvc, cfg.PublicURL), logger)
		if err != nil {
			return err
		}
		web = app
	}
	deps := routerDeps{
		DB:            pool,
		Users:         usersHandler,
		Account:       user.NewAccountHandler(accounts, usersHandler),
		Catalog:       catalog.NewHandler(catalogSvc, logger),
		Admin:         admin.NewHandler(admins, logger),
		Vehicles:      vehicle.NewHandler(vehicles, logger),
		Search:        search.NewHandler(searchSvc, logger),
		Bidding:       bidding.NewHandler(bids, checkoutFacade, logger),
		Notifications: notification.NewHandler(notifications, logger),
		Media:         media.Handler(),
		WS:            hub,
		Rates:         money.RatesHandler(rates, logger),
		Checkout:      checkout.NewHandler(checkoutFacade, logger),
		Auctions:      auction.NewHandler(auctions, logger),
		Messaging:     messaging.NewHandler(messages, logger),
		DevPayments:   devPaymentsHandler,
		Dev:           dev,
		Sitemap:       sitemap(searchSvc, cfg.PublicURL, logger),
		Robots:        robots(cfg.PublicURL),
		Web:           web,
	}
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           newRouter(logger, cfg, deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	// ListenAndServe blocks, so run it in a goroutine and report its result on a channel.
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		serverErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		// Failed to start (e.g. port in use) or crashed before any signal.
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining connections", "timeout", cfg.ShutdownTimeout)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	// Every step below runs even when an earlier one fails (a request still running when the
	// timeout ends): returning early would cut the WebSockets without a close frame and drop
	// the notifications still queued on the bus. The errors are reported together at the end.
	var errs []error
	if err := srv.Shutdown(shutdownCtx); err != nil {
		errs = append(errs, fmt.Errorf("http server shutdown: %w", err))
	}
	// ListenAndServe returned as soon as Shutdown was called, with http.ErrServerClosed;
	// anything else is a real error.
	if err := <-serverErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		errs = append(errs, fmt.Errorf("http server: %w", err))
	}
	// If HTTP used up the whole timeout, the steps below get a short grace of their own:
	// with an expired context the bus would return without draining anything.
	drainCtx := shutdownCtx
	if shutdownCtx.Err() != nil {
		var cancelDrain context.CancelFunc
		drainCtx, cancelDrain = context.WithTimeout(context.Background(), drainGrace)
		defer cancelDrain()
	}
	// Shutdown doesn't wait for WebSockets (hijacked connections): close them here, so
	// browsers reconnect to the next instance.
	if err := hub.Shutdown(drainCtx); err != nil {
		errs = append(errs, fmt.Errorf("websocket shutdown: %w", err))
	}
	// Drain the bus after HTTP and the scheduler (nothing can publish any more) and before the
	// pool closes (subscribers may still need the database).
	stopScheduler()
	if err := bus.Shutdown(drainCtx); err != nil {
		errs = append(errs, err)
	}
	// The bus handed the last notifications to the background; let them reach the database.
	if err := notifications.Wait(drainCtx); err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}

	logger.Info("server stopped cleanly")
	return nil
}

// newLogger returns a JSON logger in production and a human-readable text logger in development.
// carListingStore connects the vehicle module's ListingStore port to catalog's repository, on
// the pool or on the transaction vehicle writes the cars row in.
func carListingStore(rates money.Rates) vehicle.ListingStoreOn {
	return func(db vehicle.DB) vehicle.ListingStore { return catalog.NewPostgresRepository(db, rates) }
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
