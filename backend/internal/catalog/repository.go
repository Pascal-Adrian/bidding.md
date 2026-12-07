package catalog

import (
	"context"
	"fmt"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
)

// PostgresRepository implements Repository with the sqlc queries in db/queries/categories.sql.
type PostgresRepository struct {
	q *dbgen.Queries
}

// NewPostgresRepository works on a pool, a single connection or a transaction (all dbgen.DBTX).
func NewPostgresRepository(db dbgen.DBTX) *PostgresRepository {
	return &PostgresRepository{q: dbgen.New(db)}
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) ListCategories(ctx context.Context) ([]CategoryRecord, error) {
	rows, err := r.q.ListCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("catalog: list categories: %w", err)
	}
	records := make([]CategoryRecord, len(rows))
	for i, row := range rows {
		records[i] = CategoryRecord{
			ID:       row.ID,
			ParentID: row.ParentID.Int32, // 0 when NULL (Valid is false)
			Slug:     row.Slug,
			Name:     row.Name,
			Position: row.Position,
		}
	}
	return records, nil
}
