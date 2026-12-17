-- My account (user module): profile, notification switches, password, signed-in devices and
-- deleting the account.

-- name: UpdateProfile :one
UPDATE users SET display_name = @display_name, city = @city
WHERE id = @id AND deleted_at IS NULL
RETURNING *;

-- name: SetAvatarKey :one
-- Sets the profile photo and returns the previous key, so its file can be deleted.
UPDATE users SET avatar_key = @avatar_key
FROM (SELECT u.avatar_key AS previous FROM users u WHERE u.id = @id FOR UPDATE) old
WHERE users.id = @id AND users.deleted_at IS NULL
RETURNING old.previous::text;

-- name: UpdateNotificationPrefs :one
UPDATE users
SET notify_outbid = @outbid, notify_watched = @watched, notify_results = @results, notify_news = @news
WHERE id = @id AND deleted_at IS NULL
RETURNING *;

-- name: ChangePassword :execrows
-- Stores the new password and signs out every other device (the current session is kept).
WITH signed_out AS (
    DELETE FROM sessions WHERE sessions.user_id = @user_id AND sessions.token_hash <> @keep_token_hash
)
UPDATE users SET password_hash = @password_hash
WHERE users.id = @user_id AND users.deleted_at IS NULL;

-- name: ListSessions :many
-- The user's sessions that are still valid, the current one first.
SELECT id, user_agent, ip, created_at, last_seen_at, (token_hash = @current_token_hash)::boolean AS current
FROM sessions
WHERE user_id = @user_id AND expires_at > @now
ORDER BY current DESC, last_seen_at DESC;

-- name: DeleteSessionByID :execrows
DELETE FROM sessions WHERE user_id = @user_id AND id = @id;

-- name: DeleteOtherSessions :execrows
DELETE FROM sessions WHERE user_id = @user_id AND token_hash <> @keep_token_hash;

-- name: LockAccount :one
-- The first statement of the deletion transaction: locks the users row FOR UPDATE, so a bid
-- (LockBidder) or a listing submit (LockSeller) running at the same moment either commits first
-- and is counted by AccountObligations below, or waits and then sees the account deleted.
SELECT u.id FROM users u WHERE u.id = @id AND u.deleted_at IS NULL FOR UPDATE;

-- name: AccountObligations :one
-- What stops an account from being deleted (read-only, over catalog's, auction's and bidding's
-- tables): listings in review or with an auction that isn't over, high bids on running
-- auctions, and deals in progress as buyer or seller.
SELECT
    (SELECT count(*) FROM listings l
       LEFT JOIN auctions a ON a.listing_id = l.id
      WHERE l.seller_id = @user_id
        AND (l.status = 'pending_review'
             OR (l.status = 'approved' AND (a.id IS NULL OR a.state NOT IN ('sold', 'unsold', 'relisted', 'cancelled')))))::int AS listings,
    (SELECT count(*) FROM auctions a
      WHERE a.state IN ('scheduled', 'active', 'extended')
        AND (SELECT b.bidder_id FROM bids b
              WHERE b.auction_id = a.id AND b.retracted_at IS NULL
              ORDER BY b.amount_minor DESC, b.placed_at LIMIT 1) = @user_id)::int AS leading_bids,
    (SELECT count(*) FROM auctions a
       JOIN listings l ON l.id = a.listing_id
      WHERE a.state IN ('ended', 'awaiting_completion', 'negotiation', 'buyer_backed_out', 'second_chance_offer')
        AND (a.buyer_id = @user_id OR l.seller_id = @user_id))::int AS deals;

-- name: DeleteAccount :one
-- Removes the personal data and the login but keeps the row, which bids, listings and deals
-- point at: the email becomes an address that can't receive mail (so it can be registered
-- again), the password can never match, and every session, code and watched auction goes.
-- Returns the profile photo key, so its file can be deleted.
WITH old AS (
    SELECT u.avatar_key FROM users u WHERE u.id = @id AND u.deleted_at IS NULL FOR UPDATE
), signed_out AS (
    DELETE FROM sessions WHERE sessions.user_id = @id
), codes AS (
    DELETE FROM verification_codes WHERE verification_codes.user_id = @id
), unwatched AS (
    DELETE FROM watchlist WHERE watchlist.user_id = @id
)
UPDATE users
SET email = 'deleted+' || users.id::text || '@deleted.invalid',
    password_hash = '', phone = NULL, email_verified_at = NULL, phone_verified_at = NULL,
    display_name = '', city = '', avatar_key = '', deleted_at = @now
FROM old
WHERE users.id = @id
RETURNING old.avatar_key::text;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = @id;

-- name: GetActiveUserByID :one
-- Like GetUserByID, but a deleted account is not found.
SELECT * FROM users WHERE id = @id AND deleted_at IS NULL;

-- name: WatchListing :exec
-- Watching an approved listing (one that has or will get an auction) twice changes nothing.
INSERT INTO watchlist (user_id, listing_id)
SELECT @user_id, l.id FROM listings l WHERE l.id = @listing_id AND l.status = 'approved'
ON CONFLICT DO NOTHING;

-- name: ListingWatchable :one
SELECT EXISTS (SELECT 1 FROM listings WHERE id = @listing_id AND status = 'approved')::boolean;

-- name: UnwatchListing :exec
DELETE FROM watchlist WHERE user_id = @user_id AND listing_id = @listing_id;
