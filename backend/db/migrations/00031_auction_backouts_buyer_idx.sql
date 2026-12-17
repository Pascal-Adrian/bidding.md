-- Every bid asks whether the bidder ever backed out of a won auction (they are banned from
-- bidding, ADR 0019). The primary key starts with auction_id, so it doesn't help there.

-- +goose Up
CREATE INDEX auction_backouts_buyer_idx ON auction_backouts (buyer_id);

-- +goose Down
DROP INDEX auction_backouts_buyer_idx;
