-- A second-chance offer below the hidden reserve needs the seller's acceptance as well as the
-- bidder's (ADR 0009). The first of the two to accept is stored like a negotiation's standing
-- offer (offer_minor = the offered price, offer_by = who accepted), so the constraint that
-- kept offers to negotiations now allows them in second-chance offers too.

-- +goose Up
ALTER TABLE auctions
    DROP CONSTRAINT auctions_offer_in_negotiation,
    ADD CONSTRAINT auctions_offer_in_deal CHECK (
        offer_minor IS NULL OR state IN ('negotiation', 'second_chance_offer'));

-- +goose Down
UPDATE auctions SET offer_minor = NULL, offer_by = NULL WHERE state = 'second_chance_offer';
ALTER TABLE auctions
    DROP CONSTRAINT auctions_offer_in_deal,
    ADD CONSTRAINT auctions_offer_in_negotiation CHECK (offer_minor IS NULL OR state = 'negotiation');
