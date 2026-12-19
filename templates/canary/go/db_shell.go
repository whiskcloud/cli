//purity:shell

package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (d *DB) For(ctx context.Context, c Caller, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		audience, userID := callerSettings(c)
		if _, err := tx.Exec(ctx, `select set_config('whisk.audience', $1, true), set_config('whisk.user_id', $2, true)`, audience, userID); err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, changedBySQL, c.Email, c.Agent, c.Request)
		return err
	})
}
