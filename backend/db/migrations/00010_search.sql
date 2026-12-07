-- Search (search module reads, catalog writes): the listing's price in EUR, and indexes for
-- the search filters and sorts.
--
-- price_eur_minor is the price a card shows (start price of an auction, the fixed price of a
-- buy-it-now; the current bid once bidding exists), converted to EUR so listings in USD and
-- MDL can be filtered and sorted together. The catalog repository fills it on every write
-- through money.Rates (fixed placeholder rates until the BNM adapter exists; that step also
-- refreshes the column when rates change).

-- +goose Up
ALTER TABLE listings ADD COLUMN price_eur_minor bigint NOT NULL DEFAULT 0 CHECK (price_eur_minor >= 0);

-- Existing rows: the same placeholder rates as money.PlaceholderRates.
UPDATE listings SET price_eur_minor = round(
    coalesce(start_price_minor, buy_now_minor) * CASE currency
        WHEN 'EUR' THEN 1.0 WHEN 'USD' THEN 0.92 WHEN 'MDL' THEN 1 / 19.5 END);

-- Search only shows approved listings, so these are partial indexes.
CREATE INDEX listings_approved_price_idx ON listings (price_eur_minor) WHERE status = 'approved';
CREATE INDEX listings_approved_reviewed_idx ON listings (reviewed_at DESC) WHERE status = 'approved';

-- Make is matched exactly and model by prefix ("Passat" finds "Passat B8 Variant"), both
-- ignoring case; text_pattern_ops lets LIKE 'prefix%' use the index.
CREATE INDEX cars_make_model_idx ON cars (lower(make), lower(model) text_pattern_ops);
CREATE INDEX cars_year_idx ON cars (year);
CREATE INDEX cars_mileage_idx ON cars (mileage_km);
CREATE INDEX cars_region_idx ON cars (region, sector);

-- +goose Down
DROP INDEX cars_region_idx;
DROP INDEX cars_mileage_idx;
DROP INDEX cars_year_idx;
DROP INDEX cars_make_model_idx;
DROP INDEX listings_approved_reviewed_idx;
DROP INDEX listings_approved_price_idx;
ALTER TABLE listings DROP COLUMN price_eur_minor;
