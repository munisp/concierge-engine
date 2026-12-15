package main

import (
	"context"
	"database/sql"
	"log"
)

// sweepLock makes a background sweep run on one core-api replica at a time
// (15 Dec 2026). Each tick takes a Postgres transaction-scoped advisory lock
// named after the sweep; a replica that doesn't get it skips that tick. The
// lock lives exactly as long as the transaction, so a replica that dies
// mid-sweep releases it with its connection, and nothing can leak it.
// With the in-memory store (dev/tests) there is one process: fn just runs.
type sweepLock struct{ db *sql.DB }

func (l sweepLock) run(ctx context.Context, name string, fn func()) {
	if l.db == nil {
		fn()
		return
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("%s: skipped this tick, no database for the sweep lock: %v", name, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	var got bool
	if err := tx.QueryRowContext(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))`, "concierge-sweep:"+name).Scan(&got); err != nil {
		log.Printf("%s: skipped this tick, sweep lock: %v", name, err)
		return
	}
	if !got {
		return // another replica is running this sweep
	}
	fn()
}
