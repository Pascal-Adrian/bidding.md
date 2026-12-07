-- Car attributes of a listing (vehicle module). One row per car listing; the generic part
-- (seller, category = body type, title, prices) is in listings. No customs column: every car
-- sold is customs-cleared and the price includes it.
-- The checks repeat CarListingBuilder.Build's rules (internal/vehicle/builder.go), except the
-- ones that need Go: region and sector from the lists in regions.go, and the newest model year.

-- +goose Up
CREATE TYPE car_fuel AS ENUM ('petrol', 'diesel', 'lpg', 'hybrid', 'plug_in_hybrid', 'electric');
CREATE TYPE car_gearbox AS ENUM ('manual', 'automatic');
CREATE TYPE car_drivetrain AS ENUM ('fwd', 'rwd', 'awd');
CREATE TYPE car_steering AS ENUM ('left', 'right');
CREATE TYPE car_color AS ENUM ('black', 'white', 'silver', 'grey', 'blue', 'red', 'green',
                               'brown', 'beige', 'yellow', 'orange', 'other');

CREATE TABLE cars (
    listing_id  uuid           PRIMARY KEY REFERENCES listings (id) ON DELETE CASCADE,
    make        text           NOT NULL CHECK (char_length(make) BETWEEN 1 AND 40),
    model       text           NOT NULL CHECK (char_length(model) BETWEEN 1 AND 60),
    year        integer        NOT NULL CHECK (year BETWEEN 1950 AND 2100), -- Go caps it at next year
    mileage_km  integer        NOT NULL CHECK (mileage_km BETWEEN 0 AND 2000000),
    fuel        car_fuel       NOT NULL,
    gearbox     car_gearbox    NOT NULL,
    drivetrain  car_drivetrain NOT NULL,
    engine_cc   integer        NOT NULL,
    power_hp    integer        NOT NULL CHECK (power_hp BETWEEN 1 AND 2000),
    color       car_color      NOT NULL,
    -- Not unique: the same car can be relisted (a new listing) after it didn't sell.
    vin         text           NOT NULL CHECK (vin ~ '^[A-HJ-NPR-Z0-9]{17}$'),
    steering    car_steering   NOT NULL,
    region      text           NOT NULL CHECK (region ~ '^[a-z]+(-[a-z]+)*$'), -- slug, see regions.go
    sector      text           NOT NULL DEFAULT '' CHECK (char_length(sector) <= 60),
    highlights  text           NOT NULL DEFAULT '' CHECK (char_length(highlights) <= 100),
    CONSTRAINT cars_engine_matches_fuel CHECK (
        (fuel = 'electric' AND engine_cc = 0)
     OR (fuel <> 'electric' AND engine_cc BETWEEN 50 AND 10000)
    )
);

CREATE INDEX cars_vin_idx ON cars (vin); -- search box: "Make, model or VIN"

-- +goose Down
DROP TABLE cars;
DROP TYPE car_color;
DROP TYPE car_steering;
DROP TYPE car_drivetrain;
DROP TYPE car_gearbox;
DROP TYPE car_fuel;
