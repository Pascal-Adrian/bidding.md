package main

import (
	"context"
	"errors"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/auction"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/vehicle"
)

// relistAuctions adapts auction.Service to vehicle.Auctions: vehicle doesn't import auction,
// and auction's errors become vehicle's (a car that isn't unsold, or isn't the seller's, can't
// be relisted).
type relistAuctions struct{ svc *auction.Service }

func (a relistAuctions) Relist(ctx context.Context, listingID, sellerID string) error {
	err := a.svc.Relist(ctx, listingID, sellerID)
	if errors.Is(err, auction.ErrNotFound) || errors.Is(err, auction.ErrInvalidTransition) {
		return vehicle.ErrNotRelistable
	}
	return err
}
