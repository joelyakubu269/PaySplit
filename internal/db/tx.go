package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WithTx runs fn inside a database transaction (ADR-005). If fn returns an error
// the transaction is rolled back; otherwise it is committed. The callback receives
// a *Queries bound to the transaction so all reads and writes in one financial
// operation share a single consistent snapshot.
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(q *Queries) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	if err := fn(New(tx)); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// WithTxTx is WithTx for an already-open transaction, used when a caller has
// begun one manually (for example to take row locks before calling a service).
func WithTxTx(ctx context.Context, tx pgx.Tx, fn func(q *Queries) error) error {
	if err := fn(New(tx)); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}
