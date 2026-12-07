-- name: CreatePhoto :one
-- Appended after the listing's last photo. Run it after LockEditableListing in the same
-- transaction: max(position) is only safe while no other photo of the listing is being added.
INSERT INTO listing_photos (listing_id, storage_key, position, content_type, width, height, size_bytes)
VALUES (@listing_id, @storage_key,
        (SELECT coalesce(max(position) + 1, 0) FROM listing_photos WHERE listing_id = @listing_id),
        @content_type, @width, @height, @size_bytes)
RETURNING *;

-- name: ListPhotos :many
SELECT * FROM listing_photos WHERE listing_id = $1 ORDER BY position;

-- name: ListPhotosByListingIDs :many
-- The photos of several listings in one query (a seller's listings page), in order per listing.
SELECT * FROM listing_photos WHERE listing_id = ANY(@listing_ids::uuid[]) ORDER BY listing_id, position;

-- name: CountPhotos :one
SELECT count(*)::integer FROM listing_photos WHERE listing_id = $1;

-- name: DeletePhoto :one
DELETE FROM listing_photos WHERE id = @id AND listing_id = @listing_id RETURNING *;

-- name: ShiftPhotosDown :exec
-- Closes the gap after a deleted photo.
UPDATE listing_photos SET position = position - 1
WHERE listing_id = @listing_id AND position > @position;

-- name: SetPhotoPosition :execrows
UPDATE listing_photos SET position = @position WHERE id = @id AND listing_id = @listing_id;
