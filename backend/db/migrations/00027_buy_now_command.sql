-- Buying at the buy-now price is a bid command too (BuyNow in internal/bidding/command.go): the
-- purchase is stored as the auction's last bid, at that price.

-- +goose Up
ALTER TYPE bid_command_kind ADD VALUE 'buy_now';

-- Says the same as before for the old kinds, without naming the new value: Postgres can't use
-- an enum value in the transaction that adds it.
ALTER TABLE bid_commands
    DROP CONSTRAINT bid_commands_amount_matches_kind,
    ADD CONSTRAINT bid_commands_amount_matches_kind CHECK ((kind = 'retract_bid') = (amount_minor IS NULL));

-- +goose Down
-- Postgres can't drop an enum value, so the type is rebuilt. A purchase becomes a placed bid:
-- it has the same effect on the bids.
ALTER TABLE bid_commands DROP CONSTRAINT bid_commands_amount_matches_kind;
ALTER TYPE bid_command_kind RENAME TO bid_command_kind_old;
CREATE TYPE bid_command_kind AS ENUM ('place_bid', 'retract_bid');
ALTER TABLE bid_commands
    ALTER COLUMN kind TYPE bid_command_kind USING
        (CASE WHEN kind::text = 'buy_now' THEN 'place_bid' ELSE kind::text END)::bid_command_kind;
DROP TYPE bid_command_kind_old;
ALTER TABLE bid_commands
    ADD CONSTRAINT bid_commands_amount_matches_kind CHECK ((kind = 'place_bid') = (amount_minor IS NOT NULL));
