//go:build integration

package database_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/database"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/testdb"
)

// The pattern every org table in Rentora uses.
const schema = `
CREATE TABLE renters (org_id uuid NOT NULL, name text NOT NULL);
ALTER TABLE renters ENABLE ROW LEVEL SECURITY;
ALTER TABLE renters FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON renters
  USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
  WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);`

var (
	ctx   = context.Background()
	mehra = uuid.New()
	gupta = uuid.New()
)

func add(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, name string) {
	t.Helper()
	if err := database.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO renters VALUES ($1, $2)`, org, name)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestIntegration_OrgsCannotSeeEachOther(t *testing.T) {
	pool := testdb.New(t, schema)
	add(t, pool, mehra, "Ravi")
	add(t, pool, gupta, "Sita")

	// The query has no WHERE org_id on purpose: PostgreSQL must still hide
	// the other org.
	err := database.InOrg(ctx, pool, mehra, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT name FROM renters`)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(names) != 1 || names[0] != "Ravi" {
			t.Errorf("mehra sees %v", names)
		}
		for _, q := range []string{`UPDATE renters SET name = 'x' WHERE name = 'Sita'`, `DELETE FROM renters WHERE name = 'Sita'`} {
			tag, err := tx.Exec(ctx, q)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("mehra changed gupta's row: %s", q)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntegration_CannotWriteIntoAnotherOrg(t *testing.T) {
	pool := testdb.New(t, schema)
	err := database.InOrg(ctx, pool, mehra, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO renters VALUES ($1, 'planted')`, gupta)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Errorf("want a row-level security error, got %v", err)
	}
}

func TestIntegration_OrgDoesNotStayOnTheConnection(t *testing.T) {
	pool := testdb.New(t, schema)
	add(t, pool, mehra, "Ravi")
	for range 20 { // enough to reuse the pooled connection that served mehra
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM renters`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatal("a query without an org sees rows")
		}
	}
}

func TestIntegration_OrgIsRequired(t *testing.T) {
	pool := testdb.New(t, schema)
	err := database.InOrg(ctx, pool, uuid.Nil, func(pgx.Tx) error { t.Error("ran without an org"); return nil })
	if err == nil {
		t.Error("expected an error")
	}
}

func TestIntegration_OpenRefusesAdminLogin(t *testing.T) {
	testdb.New(t, schema) // fails clearly when the URL is missing
	if pool, err := database.Open(ctx, os.Getenv("TEST_DATABASE_URL")); err == nil {
		pool.Close()
		t.Error("a login that bypasses row-level security was accepted")
	}
}
