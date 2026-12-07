-- Category tree (catalog module): an adjacency list, each row points at its parent.
-- The Go side turns the rows into a Composite tree (internal/catalog/category.go).

-- +goose Up
CREATE TABLE categories (
    id        integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parent_id integer REFERENCES categories (id) ON DELETE RESTRICT, -- null = top-level category
    slug      text    NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'), -- URL-safe, stable
    name      text    NOT NULL CHECK (name <> ''),                 -- English; locales come later
    position  integer NOT NULL DEFAULT 0,                          -- order among siblings
    CHECK (parent_id <> id)
);

CREATE INDEX categories_parent_id_idx ON categories (parent_id);

-- Seed: Vehicles → Cars → body types. Slugs are looked up by slug, never by id, so the ids that
-- IDENTITY hands out don't matter.
INSERT INTO categories (parent_id, slug, name, position) VALUES (NULL, 'vehicles', 'Vehicles', 0);
INSERT INTO categories (parent_id, slug, name, position)
SELECT id, 'cars', 'Cars', 0 FROM categories WHERE slug = 'vehicles';
INSERT INTO categories (parent_id, slug, name, position)
SELECT c.id, b.slug, b.name, b.position
FROM categories c
CROSS JOIN (VALUES
    ('sedan',       'Sedan',       0),
    ('hatchback',   'Hatchback',   1),
    ('wagon',       'Wagon',       2),
    ('suv',         'SUV',         3),
    ('coupe',       'Coupe',       4),
    ('convertible', 'Convertible', 5),
    ('minivan',     'Minivan',     6),
    ('pickup',      'Pickup',      7),
    ('van',         'Van',         8)
) AS b (slug, name, position)
WHERE c.slug = 'cars';

-- +goose Down
DROP TABLE categories;
