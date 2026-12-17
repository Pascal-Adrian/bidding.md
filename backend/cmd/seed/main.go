// Command seed fills a development database with demo data: 17 verified accounts (one
// moderator) and 30 Moldovan car listings with photos, of which 19 auctions are taking bids
// (some ending within the hour), 9 are upcoming and 2 wait for review.
//
// It goes through the modules' services, as the API would: register, create the listing
// (Builder + Factory Method), upload photos, submit, approve (the auction is created from
// ListingApproved), start the auction (State) and place bids (Command + Chain of
// Responsibility). Only what a demo has to fake is written with SQL: the accounts are marked
// verified, and the active auctions' windows and bids are moved into the past, since an
// auction runs at least a day and a new one can only start in the future.
//
// Run it with `make seed` (in the backend container, so the photos land in its media volume).
// It refuses to run in production and does nothing if the demo accounts already exist.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/bidding"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/auth"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/config"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/eventbus"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/mail"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/sms"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/user"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle/vinmock"
)

// auctionLength is how long every seeded auction runs.
const auctionLength = 7 * day

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if err := run(ctx, logger); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

// seeder holds the services the seed drives.
type seeder struct {
	pool      *pgxpool.Pool
	users     *user.Service
	catalog   *catalog.Service
	vehicles  *vehicle.Service
	auctions  *auction.Service
	bids      *bidding.Service
	approvals *eventbus.InProcessBus // ListingApproved → auction, drained before bidding
	events    *eventbus.InProcessBus // everything else; nobody listens
	now       time.Time
	rnd       *rand.Rand
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.IsProduction() {
		return errors.New("refusing to seed a production database")
	}
	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	var seeded bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1)`, people[1].email).Scan(&seeded); err != nil {
		return fmt.Errorf("check for earlier seed: %w", err)
	}
	if seeded {
		fmt.Println("The demo data is already there (" + people[1].email + " exists); nothing to do.")
		return nil
	}

	media, err := storage.NewLocalDisk(cfg.MediaDir, "/media")
	if err != nil {
		return err
	}
	s := &seeder{
		pool:      pool,
		approvals: eventbus.New(logger, eventbus.DefaultBufferSize),
		events:    eventbus.New(logger, eventbus.DefaultBufferSize),
		now:       time.Now().UTC(),
		rnd:       rand.New(rand.NewPCG(2026, 12)), // fixed seed: the same bids on every run
	}
	s.users = user.NewService(user.NewPostgresRepository(pool), s.events,
		mail.NewSMTPSender(cfg.SMTPAddr, cfg.MailFrom), sms.NewLogSender(logger), logger)
	s.catalog = catalog.NewService(catalog.NewPostgresRepository(pool, money.PlaceholderRates()), media, s.approvals, logger)
	s.vehicles = vehicle.NewService(vinmock.NewAdapter(vinmock.NewClient()),
		vehicle.NewPostgresRepository(pool, func(q vehicle.DB) vehicle.ListingStore {
			return catalog.NewPostgresRepository(q, money.PlaceholderRates())
		}),
		s.catalog)
	bidRepo := bidding.NewPostgresRepository(pool)
	s.auctions = auction.NewService(auction.NewPostgresRepository(pool), bidRepo, s.events, logger)
	if err := s.auctions.SubscribeListingApproved(s.approvals); err != nil {
		return err
	}
	increments := bidding.DefaultIncrementSchedule()
	s.bids = bidding.NewService(s.auctions, bidRepo, bidding.DefaultChain(increments, money.PlaceholderRates()),
		bidding.BuyNowChain(money.PlaceholderRates()),
		increments, s.events, logger)

	if err := s.seed(ctx); err != nil {
		return err
	}
	fmt.Printf("Seeded %d accounts and %d car listings.\n", len(people), len(lots))
	fmt.Printf("Log in as any of them with the password %q; the moderator is %s.\n", seedPassword, adminEmail)
	return nil
}

func (s *seeder) seed(ctx context.Context) error {
	ids, err := s.accounts(ctx)
	if err != nil {
		return err
	}
	listingIDs := make([]string, len(lots))
	for i, l := range lots {
		if listingIDs[i], err = s.listing(ctx, ids[l.seller], l, i); err != nil {
			return fmt.Errorf("listing %d (%s %s): %w", i+1, l.make, l.model, err)
		}
		fmt.Printf("  listing %2d/%d: %s %s\n", i+1, len(lots), l.make, l.model)
	}
	for i, l := range lots {
		if l.phase == pending {
			continue
		}
		if _, err := s.catalog.Approve(ctx, listingIDs[i], ids[0], s.window(l)); err != nil {
			return fmt.Errorf("approve %s %s: %w", l.make, l.model, err)
		}
	}
	// The auction module creates the auctions from ListingApproved, asynchronously: Shutdown
	// waits until it has handled every approval.
	if err := s.approvals.Shutdown(ctx); err != nil {
		return err
	}
	for i, l := range lots {
		if l.phase != active {
			continue
		}
		if err := s.start(ctx, listingIDs[i], ids, l); err != nil {
			return fmt.Errorf("start %s %s: %w", l.make, l.model, err)
		}
	}
	return s.events.Shutdown(ctx)
}

// accounts registers everyone in people, marks them verified (email and phone) with a profile
// and an account age, and makes people[0] the moderator. It returns the user IDs.
func (s *seeder) accounts(ctx context.Context) ([]string, error) {
	ids := make([]string, len(people))
	for i, p := range people {
		login, err := s.users.Register(ctx, user.RegisterRequest{Email: p.email, Password: seedPassword})
		if err != nil {
			return nil, fmt.Errorf("register %s: %w", p.email, err)
		}
		ids[i] = login.User.ID
		created := s.now.Add(-p.age)
		if _, err := s.pool.Exec(ctx, `
			UPDATE users SET email_verified_at = $2, phone = $3, phone_verified_at = $2,
			                 display_name = $4, city = $5, created_at = $2
			WHERE id = $1`, ids[i], created, p.phone, p.name, p.city); err != nil {
			return nil, fmt.Errorf("verify %s: %w", p.email, err)
		}
		// Register logged them in; nobody holds that session.
		if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, ids[i]); err != nil {
			return nil, err
		}
	}
	if err := s.users.GrantAdmin(ctx, adminEmail); err != nil {
		return nil, err
	}
	return ids, nil
}

// listing creates lot i as its seller would: the car listing, its photos, then submit.
func (s *seeder) listing(ctx context.Context, sellerID string, l lot, i int) (string, error) {
	view, err := s.vehicles.Create(ctx, sellerID, vehicle.CarListingRequest{
		Type: l.typ, Currency: l.currency,
		StartPrice: l.start * 100, ReservePrice: l.reserve * 100, BuyNowPrice: l.buyNow * 100,
		Make: l.make, Model: l.model, Year: l.year, MileageKm: l.km,
		Fuel: vehicle.Fuel(l.fuel), Gearbox: vehicle.Gearbox(l.gearbox), Drivetrain: vehicle.Drivetrain(l.drive),
		Body: l.body, EngineCC: l.cc, PowerHP: l.hp, Color: vehicle.Color(l.color), VIN: vin(l, i),
		Steering: vehicle.SteeringLeft, Region: l.region, Sector: l.sector,
		Highlights: l.highlights, Description: l.description,
	})
	if err != nil {
		return "", err
	}
	id := view.Listing.Core().ID
	for n := range photoCount {
		data, err := photo(l, n)
		if err != nil {
			return "", err
		}
		if _, err := s.catalog.AddPhoto(ctx, id, sellerID, data); err != nil {
			return "", fmt.Errorf("photo %d: %w", n+1, err)
		}
	}
	if _, err := s.catalog.Submit(ctx, id, auth.Identity{UserID: sellerID, Role: "user", Verified: true}); err != nil {
		return "", err
	}
	return id, nil
}

// window is the auction window the moderator approves. An upcoming lot starts at the given
// time (on the hour); an active one gets a window an hour from now, which start then moves
// into the past (approval only accepts a future start).
func (s *seeder) window(l lot) catalog.Schedule {
	start := s.now.Add(time.Hour)
	if l.phase == upcoming {
		start = s.now.Add(l.at).Truncate(time.Hour)
		if !start.After(s.now) {
			start = start.Add(time.Hour)
		}
	}
	return catalog.Schedule{StartsAt: start, EndsAt: start.Add(auctionLength)}
}

// start makes lot l's auction active: its window is moved so it ends l.at from now (it began
// auctionLength before that, as if listed last week), the auction is advanced to Active, and
// l.bids bids are placed and dated between the start and now.
func (s *seeder) start(ctx context.Context, listingID string, ids []string, l lot) error {
	end := s.now.Add(l.at).Truncate(time.Minute)
	begin := end.Add(-auctionLength)
	var auctionID string
	err := s.pool.QueryRow(ctx, `
		WITH moved AS (
			UPDATE listings SET auction_starts_at = $2::timestamptz, auction_ends_at = $3,
			                    submitted_at = $2::timestamptz - interval '2 days',
			                    reviewed_at = $2::timestamptz - interval '6 hours'
			WHERE id = $1
		)
		UPDATE auctions SET starts_at = $2, ends_at = $3 WHERE listing_id = $1 RETURNING id`,
		listingID, begin, end).Scan(&auctionID)
	if err != nil {
		return fmt.Errorf("move the window: %w", err)
	}
	if _, err := s.auctions.Advance(ctx, auctionID); err != nil { // Scheduled → Active
		return err
	}

	// Bidders: anyone but the seller and the moderator, in a shuffled order.
	var bidders []string
	for i, id := range ids[1:] {
		if i+1 != l.seller {
			bidders = append(bidders, id)
		}
	}
	s.rnd.Shuffle(len(bidders), func(i, j int) { bidders[i], bidders[j] = bidders[j], bidders[i] })
	bidders = bidders[:min(len(bidders), 2+l.bids/3)] // a few people bid against each other

	var placed []string
	for n := range l.bids {
		h, err := s.bids.History(ctx, auctionID)
		if err != nil {
			return err
		}
		amount := h.MinimumBid
		if h.HasHigh {
			step := h.MinimumBid.Amount - h.High.Amount.Amount
			amount.Amount += int64(s.rnd.IntN(4)) * step // sometimes more than the minimum
		}
		bidder := bidders[n%len(bidders)]
		if h.HasHigh && h.High.BidderID == bidder { // nobody outbids themselves
			bidder = bidders[(n+1)%len(bidders)]
		}
		rec, err := s.bids.Execute(ctx, bidding.PlaceBid{
			Auction: auctionID, Amount: amount, Bidder: bidding.Bidder{ID: bidder, Verified: true},
		})
		if err != nil {
			return fmt.Errorf("bid %d: %w", n+1, err)
		}
		placed = append(placed, rec.BidID)
	}
	return s.dateBids(ctx, placed, begin)
}

// dateBids spreads the bids, in order, between an hour after begin and three minutes ago,
// later bids closer together (bidding picks up towards the end).
func (s *seeder) dateBids(ctx context.Context, bidIDs []string, begin time.Time) error {
	from, to := begin.Add(time.Hour), s.now.Add(-3*time.Minute)
	times := make([]time.Time, len(bidIDs))
	for i := range times {
		f := float64(i+1) / float64(len(bidIDs)+1)
		f = 1 - (1-f)*(1-f) // ease out: denser near the end
		times[i] = from.Add(time.Duration(f * float64(to.Sub(from)))).Truncate(time.Second)
	}
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	for i, id := range bidIDs {
		if _, err := s.pool.Exec(ctx, `
			WITH dated AS (UPDATE bids SET placed_at = $2 WHERE id = $1)
			UPDATE bid_commands SET executed_at = $2 WHERE bid_id = $1 AND kind = 'place_bid'`,
			id, times[i]); err != nil {
			return fmt.Errorf("date bid: %w", err)
		}
	}
	return nil
}
