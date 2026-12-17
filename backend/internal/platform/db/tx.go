package db

import (
	"fmt"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/db/dbgen"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/uow"
)

// pgTx is the Postgres uow.Tx. Its field is unexported, so only Queries can use it.
type pgTx struct{ db dbgen.DBTX }

func (pgTx) UnitOfWork() {}

// Tx wraps an open transaction for the services. Only repositories call it.
func Tx(tx dbgen.DBTX) uow.Tx { return pgTx{db: tx} }

// Queries returns the sqlc queries that run in tx. Only repositories call it. It panics if tx
// doesn't come from Tx: a Postgres repository was wired to another kind of storage.
func Queries(tx uow.Tx) *dbgen.Queries {
	pg, ok := tx.(pgTx)
	if !ok {
		panic(fmt.Sprintf("db: %T is not a Postgres unit of work", tx))
	}
	return dbgen.New(pg.db)
}
