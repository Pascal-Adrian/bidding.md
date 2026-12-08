-- Bids (bidding module). Every bid change is a Command (internal/bidding/command.go):
-- bid_commands is the log of executed commands, in execution order, and replaying it in seq
-- order rebuilds the bids table. bids is what queries read (the high bid, the history).
-- Both are written in one transaction, under the auction's row lock (auctions FOR UPDATE).

-- +goose Up
CREATE TABLE bids (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    auction_id   uuid        NOT NULL REFERENCES auctions (id) ON DELETE RESTRICT,
    bidder_id    uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    amount_minor bigint      NOT NULL CHECK (amount_minor > 0), -- the listing's currency
    placed_at    timestamptz NOT NULL,
    retracted_at timestamptz,                                    -- set by a RetractBid command
    CONSTRAINT bids_retracted_after_placed CHECK (retracted_at IS NULL OR retracted_at >= placed_at)
);

-- The high bid of an auction: its highest bid that wasn't retracted.
CREATE INDEX bids_auction_amount_idx ON bids (auction_id, amount_minor DESC) WHERE retracted_at IS NULL;

CREATE TYPE bid_command_kind AS ENUM ('place_bid', 'retract_bid');

CREATE TABLE bid_commands (
    seq          bigint           GENERATED ALWAYS AS IDENTITY PRIMARY KEY, -- replay order
    auction_id   uuid             NOT NULL REFERENCES auctions (id) ON DELETE RESTRICT,
    kind         bid_command_kind NOT NULL,
    issued_by    uuid             NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    bid_id       uuid             NOT NULL REFERENCES bids (id) ON DELETE RESTRICT, -- placed or retracted
    amount_minor bigint           CHECK (amount_minor > 0),                         -- place_bid only
    executed_at  timestamptz      NOT NULL,
    CONSTRAINT bid_commands_amount_matches_kind CHECK ((kind = 'place_bid') = (amount_minor IS NOT NULL))
);

CREATE INDEX bid_commands_auction_idx ON bid_commands (auction_id, seq);

-- +goose Down
DROP TABLE bid_commands;
DROP TYPE bid_command_kind;
DROP TABLE bids;
