package catalog

import "time"

// ListingApproved is published after an admin approved a listing (pending_review → approved).
// Subscribers: auction (creates the scheduled auction); planned: notification ("listing
// approved" to the seller), search (indexes the listing).
type ListingApproved struct {
	ListingID  string
	SellerID   string
	ReviewerID string
	ApprovedAt time.Time // UTC
	// The confirmed auction window (UTC). Every approved listing has one, buy-it-now included
	// (Service.Approve uses the admin's, the seller's or the default window).
	AuctionStartsAt time.Time
	AuctionEndsAt   time.Time
}

func (ListingApproved) EventName() string { return "catalog.listing_approved" }

// ListingRejected is published after an admin sent a listing back to the seller
// (pending_review → rejected). Planned subscriber: notification ("listing needs changes",
// with the reason).
type ListingRejected struct {
	ListingID  string
	SellerID   string
	ReviewerID string
	Reason     string
	RejectedAt time.Time // UTC
}

func (ListingRejected) EventName() string { return "catalog.listing_rejected" }
