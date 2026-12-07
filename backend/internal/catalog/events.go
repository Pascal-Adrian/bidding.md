package catalog

import "time"

// ListingApproved is published after an admin approved a listing (pending_review → approved).
// Planned subscribers: notification ("listing approved" to the seller), auction (schedules the
// auction), search (indexes the listing).
type ListingApproved struct {
	ListingID  string
	SellerID   string
	ReviewerID string
	ApprovedAt time.Time // UTC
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
