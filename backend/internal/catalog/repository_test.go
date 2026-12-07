package catalog

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestSeededCategoryTree reads the categories the migration seeded and builds the tree:
// Vehicles → Cars → the nine body types. Needs a migrated database (DATABASE_URL).
func TestSeededCategoryTree(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres repository test")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })

	root, err := NewService(NewPostgresRepository(conn)).Categories(ctx)
	if err != nil {
		t.Fatalf("Categories: %v", err)
	}

	top := root.Children()
	if len(top) == 0 || top[0].Slug() != "vehicles" {
		t.Fatalf("top level = %v, want vehicles first", slugs(top))
	}
	cars, ok := root.Find("cars")
	if !ok {
		t.Fatal(`Find("cars") found nothing`)
	}
	if got := slugs(top[0].Children()); !slices.Contains(got, "cars") {
		t.Errorf("vehicles children = %v, want cars among them", got)
	}
	want := []string{"sedan", "hatchback", "wagon", "suv", "coupe", "convertible", "minivan", "pickup", "van"}
	if got := cars.LeafSlugs(); !slices.Equal(got, want) {
		t.Errorf("cars.LeafSlugs() = %v, want %v", got, want)
	}
}
