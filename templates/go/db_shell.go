//purity:shell

package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (d *DB) For(ctx context.Context, c Caller, fn func(pgx.Tx) error) error {
	_, err := readFor(ctx, d, c, func(tx pgx.Tx) (struct{}, error) { return struct{}{}, fn(tx) })
	return err
}

func readFor[T any](ctx context.Context, d *DB, c Caller, fn func(pgx.Tx) (T, error)) (T, error) {
	var none T
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return none, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	audience, userID := callerSettings(c)
	if _, err := tx.Exec(ctx, `select set_config('whisk.audience', $1, true), set_config('whisk.user_id', $2, true)`, audience, userID); err != nil {
		return none, err
	}
	out, err := fn(tx)
	if err != nil {
		return none, err
	}
	if _, err := tx.Exec(ctx, changedBySQL, c.Email, c.Agent, c.Request); err != nil {
		return none, err
	}
	return out, tx.Commit(ctx)
}
