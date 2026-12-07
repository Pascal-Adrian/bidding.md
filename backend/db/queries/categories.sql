-- name: ListCategories :many
-- Every category, flat. Ordered by position (then id) so siblings come out in display order;
-- the tree is built in Go (catalog.BuildTree), which doesn't rely on parents coming first.
SELECT id, parent_id, slug, name, position
FROM categories
ORDER BY position, id;
