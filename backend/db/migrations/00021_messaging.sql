-- Deal messaging (messaging module): one private thread per finished auction and buyer
-- (ADR 0010). The thread opens when the auction ends with a buyer (AuctionWon) or in a
-- negotiation (ReserveNotMet); a second-chance buyer gets a thread of their own, so they never
-- read the earlier buyer's messages. A closed thread is read-only for its parties; moderators
-- (admins) read and post in every thread.

-- +goose Up
CREATE TYPE message_author_role AS ENUM ('buyer', 'seller', 'moderator');
CREATE TYPE moderator_action_kind AS ENUM (
    'warn', 'suspend', 'back_out', 'second_chance', 'extend_negotiation', 'close'
);

CREATE TABLE deal_threads (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    auction_id  uuid        NOT NULL REFERENCES auctions (id),
    listing_id  uuid        NOT NULL REFERENCES listings (id),
    seller_id   uuid        NOT NULL REFERENCES users (id),
    buyer_id    uuid        NOT NULL REFERENCES users (id),
    opened_at   timestamptz NOT NULL,
    closed_at   timestamptz, -- the buyer backed out or the auction ended unsold
    overdue_at  timestamptz, -- checkout's DealOverdue: not completed 7 days after the win
    CONSTRAINT deal_threads_auction_buyer_key UNIQUE (auction_id, buyer_id),
    CONSTRAINT deal_threads_two_parties CHECK (seller_id <> buyer_id)
);

CREATE INDEX deal_threads_seller_idx ON deal_threads (seller_id, opened_at DESC);
CREATE INDEX deal_threads_buyer_idx ON deal_threads (buyer_id, opened_at DESC);
CREATE INDEX deal_threads_opened_idx ON deal_threads (opened_at DESC); -- admin list

CREATE TABLE messages (
    id           uuid                PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id    uuid                NOT NULL REFERENCES deal_threads (id),
    author_id    uuid                NOT NULL REFERENCES users (id),
    author_role  message_author_role NOT NULL,
    body         text                NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    created_at   timestamptz         NOT NULL
);

CREATE INDEX messages_thread_idx ON messages (thread_id, created_at, id);

-- One report per message and reporter; moderators see the count and the reasons.
CREATE TABLE message_reports (
    message_id   uuid        NOT NULL REFERENCES messages (id),
    reporter_id  uuid        NOT NULL REFERENCES users (id),
    reason       text        NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 500),
    reported_at  timestamptz NOT NULL,
    PRIMARY KEY (message_id, reporter_id)
);

-- Every moderator action, kept for the audit trail (ModeratorActionTaken carries the same).
CREATE TABLE moderator_actions (
    id              uuid                  PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id       uuid                  NOT NULL REFERENCES deal_threads (id),
    moderator_id    uuid                  NOT NULL REFERENCES users (id),
    action          moderator_action_kind NOT NULL,
    target_user_id  uuid                  REFERENCES users (id), -- warn, suspend, back_out
    note            text                  NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    until_at        timestamptz,          -- suspend: when it ends
    taken_at        timestamptz           NOT NULL,
    CONSTRAINT moderator_actions_target CHECK (
        (action IN ('warn', 'suspend', 'back_out')) = (target_user_id IS NOT NULL)),
    CONSTRAINT moderator_actions_until CHECK ((action = 'suspend') = (until_at IS NOT NULL))
);

CREATE INDEX moderator_actions_thread_idx ON moderator_actions (thread_id, taken_at);

-- +goose Down
DROP TABLE moderator_actions;
DROP TABLE message_reports;
DROP TABLE messages;
DROP TABLE deal_threads;
DROP TYPE moderator_action_kind;
DROP TYPE message_author_role;
