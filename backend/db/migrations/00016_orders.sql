-- Orders (checkout module): one per auction that ended with a buyer (AuctionWon). Holds the
-- buyer fee (charged through a payment provider, mock for now), both parties' sale checklists
-- and their confirmations. The car itself is paid buyer → seller outside the platform.

-- +goose Up
CREATE TYPE order_status AS ENUM (
    'awaiting_fee', -- created; contacts hidden until the buyer fee is paid
    'in_progress',  -- fee paid: contacts shown, both work through their checklist
    'completed'     -- both confirmed the handover; the auction is sold
);

CREATE TYPE fee_status AS ENUM (
    'unpaid',  -- no charge yet
    'pending', -- charge started, waiting for the provider's webhook
    'paid',
    'failed'   -- declined or abandoned; the buyer can start a new charge
);

CREATE TABLE orders (
    id                  uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    auction_id          uuid          NOT NULL UNIQUE REFERENCES auctions (id) ON DELETE RESTRICT,
    listing_id          uuid          NOT NULL REFERENCES listings (id) ON DELETE RESTRICT,
    buyer_id            uuid          NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    seller_id           uuid          NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    price_minor         bigint        NOT NULL CHECK (price_minor > 0), -- the sale price, listing's currency
    currency            currency_code NOT NULL,
    status              order_status  NOT NULL DEFAULT 'awaiting_fee',
    fee_status          fee_status    NOT NULL DEFAULT 'unpaid',
    fee_minor           bigint        CHECK (fee_minor > 0),            -- as charged (EUR, or MDL for MDL-only providers)
    fee_currency        currency_code,
    fee_provider        text,                                           -- payment.Provider: maib, paynet, mia
    fee_ref             text,                                           -- the provider's payment ID
    fee_redirect_url    text,                                           -- where the buyer pays
    fee_charged_at      timestamptz,                                    -- when the current charge started
    fee_paid_at         timestamptz,
    -- Checklist steps 1–4 as bits (step n = bit n-1, 15 = all done); step 5 is the confirmation.
    buyer_steps         smallint      NOT NULL DEFAULT 0 CHECK (buyer_steps BETWEEN 0 AND 15),
    seller_steps        smallint      NOT NULL DEFAULT 0 CHECK (seller_steps BETWEEN 0 AND 15),
    buyer_confirmed_at  timestamptz,
    seller_confirmed_at timestamptz,
    deadline_at         timestamptz   NOT NULL, -- 7 days after the win; overdue handling comes with admin
    created_at          timestamptz   NOT NULL,
    updated_at          timestamptz   NOT NULL,
    completed_at        timestamptz,
    CONSTRAINT orders_parties_differ CHECK (buyer_id <> seller_id),
    -- A charge has all of its fields; an unpaid order has none of them.
    CONSTRAINT orders_fee_complete CHECK (
        (fee_status = 'unpaid') = (fee_ref IS NULL)
        AND (fee_ref IS NULL) = (fee_minor IS NULL)
        AND (fee_ref IS NULL) = (fee_currency IS NULL)
        AND (fee_ref IS NULL) = (fee_provider IS NULL)
        AND (fee_ref IS NULL) = (fee_charged_at IS NULL)),
    CONSTRAINT orders_paid_has_time CHECK ((fee_status = 'paid') = (fee_paid_at IS NOT NULL)),
    -- Contacts and the checklist only open once the fee is paid.
    CONSTRAINT orders_status_matches_fee CHECK (status = 'awaiting_fee' OR fee_status = 'paid'),
    -- Confirming needs the four steps done; completing needs both confirmations.
    CONSTRAINT orders_confirm_after_steps CHECK (
        (buyer_confirmed_at IS NULL OR buyer_steps = 15)
        AND (seller_confirmed_at IS NULL OR seller_steps = 15)),
    CONSTRAINT orders_completed_confirmed CHECK (
        (status = 'completed') = (completed_at IS NOT NULL)
        AND (completed_at IS NULL OR (buyer_confirmed_at IS NOT NULL AND seller_confirmed_at IS NOT NULL)))
);

-- Webhooks find the order by the provider's payment ID.
CREATE UNIQUE INDEX orders_fee_ref_key ON orders (fee_provider, fee_ref) WHERE fee_ref IS NOT NULL;
CREATE INDEX orders_buyer_idx ON orders (buyer_id);
CREATE INDEX orders_seller_idx ON orders (seller_id);

-- +goose Down
DROP TABLE orders;
DROP TYPE fee_status;
DROP TYPE order_status;
