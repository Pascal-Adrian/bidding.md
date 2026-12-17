// Package uow has the Tx that services pass between modules when two modules must write in one
// database transaction (ADR 0017): a bid and the auction it changes.
package uow

// Tx is an open unit of work: everything written with it is saved together or not at all. A
// service never opens, commits or queries it. It gets one from a repository's method (e.g.
// auction.Repository.Change) and hands it to another repository, which knows what is behind
// it: Postgres repositories turn it back into queries with db.Queries. So services don't
// import the database code, and a test with in-memory repositories can pass a nil Tx.
type Tx interface {
	// UnitOfWork only marks the types that are a Tx.
	UnitOfWork()
}
