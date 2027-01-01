// Package database keeps each org's rows separate. All org data is read and
// written inside InOrg, which tells PostgreSQL which org is calling. Row-level
// security then hides every other org's rows, even if a query forgets to.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open connects and refuses a login that could bypass row-level security.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("database: the connection URL is not valid") // err may hold the password
	}
	cfg.MaxConns = 10
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "10000"
	cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "30000"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	var unsafe bool
	err = pool.QueryRow(ctx,
		`SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&unsafe)
	if err == nil && unsafe {
		err = errors.New("this login bypasses row-level security; use the <service>_app login")
	}
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	return pool, nil
}

// InOrg runs fn in a transaction limited to one org. orgID must come from
// auth.Principal or from a trusted event, never from request input.
func InOrg(ctx context.Context, pool *pgxpool.Pool, orgID uuid.UUID, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := SetOrg(ctx, tx, orgID); err != nil {
			return err
		}
		return fn(tx)
	})
}

// SetOrg limits the rest of the transaction to one org. Prefer InOrg.
func SetOrg(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	if orgID == uuid.Nil {
		return errors.New("database: an org is required")
	}
	// "true" ends the setting with the transaction, so a pooled connection
	// never carries one org into the next request.
	_, err := tx.Exec(ctx, `SELECT set_config('app.org_id', $1, true)`, orgID.String())
	return err
}
