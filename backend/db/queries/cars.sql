-- name: CreateCar :one
INSERT INTO cars (listing_id, make, model, year, mileage_km, fuel, gearbox, drivetrain,
                  engine_cc, power_hp, color, vin, steering, region, sector, highlights)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
RETURNING *;

-- name: GetCar :one
-- The body type isn't stored twice: it is the slug of the listing's category.
SELECT sqlc.embed(cars), categories.slug AS body
FROM cars
JOIN listings ON listings.id = cars.listing_id
JOIN categories ON categories.id = listings.category_id
WHERE cars.listing_id = $1;

-- name: UpdateCar :execrows
UPDATE cars
SET make = @make, model = @model, year = @year, mileage_km = @mileage_km, fuel = @fuel,
    gearbox = @gearbox, drivetrain = @drivetrain, engine_cc = @engine_cc, power_hp = @power_hp,
    color = @color, vin = @vin, steering = @steering, region = @region, sector = @sector,
    highlights = @highlights
WHERE listing_id = @listing_id;

-- name: ListCarsByListingIDs :many
SELECT sqlc.embed(cars), categories.slug AS body
FROM cars
JOIN listings ON listings.id = cars.listing_id
JOIN categories ON categories.id = listings.category_id
WHERE cars.listing_id = ANY(@listing_ids::uuid[]);
