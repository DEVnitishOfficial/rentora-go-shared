// Package testdb gives each integration test its own empty database. It is
// used only from tests.
package testdb

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/database"
)

// New runs schema as the admin login, then returns a pool using a separate
// login without special rights, as in production. It needs TEST_DATABASE_URL,
// an admin login, and fails without it so a skipped test is never mistaken for
// a passing one.
func New(t testing.TB, schema string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `task test:integration`")
	}
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec(t, admin,
		"CREATE DATABASE "+name,
		"CREATE ROLE "+name+" LOGIN PASSWORD 'local-only' NOSUPERUSER NOBYPASSRLS")
	t.Cleanup(func() {
		exec(t, admin, "DROP DATABASE "+name+" WITH (FORCE)", "DROP ROLE "+name)
	})

	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal("TEST_DATABASE_URL is not a valid URL")
	}
	u.Path = "/" + name
	exec(t, u.String(), schema,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO "+name)

	u.User = url.UserPassword(name, "local-only")
	pool, err := database.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func exec(t testing.TB, dsn string, statements ...string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	for _, s := range statements {
		if _, err := conn.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}
