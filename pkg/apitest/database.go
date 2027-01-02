package apitest

import (
	"context"
	"database/sql"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/files"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/migrations"
)

// Schema is the "up" half of every migration.
func Schema(t testing.TB, dir fs.FS) string {
	t.Helper()
	names, err := fs.Glob(dir, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatal("no migrations found", err)
	}
	var all strings.Builder
	for _, n := range names {
		raw, err := fs.ReadFile(dir, n)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		all.WriteString(up)
	}
	return all.String()
}

// CheckMigrations runs every migration up, again, down and up.
func CheckMigrations(t testing.TB, dir fs.FS) {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	name := "test_migrate_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	run := func(ctx context.Context, statement string) {
		conn, err := sql.Open("pgx", admin)
		if err != nil {
			t.Fatal("TEST_DATABASE_URL is not valid")
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	run(t.Context(), "CREATE DATABASE "+name)
	defer run(context.WithoutCancel(t.Context()), "DROP DATABASE "+name+" WITH (FORCE)")

	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal("TEST_DATABASE_URL is not valid")
	}
	u.Path = "/" + name
	for range 2 { // the second time there is nothing to do
		if err := migrations.Run(t.Context(), u.String(), dir); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	p, err := goose.NewProvider(goose.DialectPostgres, conn, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// UnprotectedTables lists the tables without row-level security.
func UnprotectedTables(t testing.TB, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT relname::text FROM pg_class
		WHERE relnamespace = 'public'::regnamespace AND relkind = 'r' AND NOT (relrowsecurity AND relforcerowsecurity) ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var open []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		open = append(open, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return open
}

// Bucket creates an empty bucket in the local S3.
func Bucket(t testing.TB, folder string) *files.Store {
	t.Helper()
	endpoint := os.Getenv("TEST_AWS_ENDPOINT")
	if endpoint == "" {
		t.Fatal("TEST_AWS_ENDPOINT is not set; run `task test`")
	}
	client := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: &endpoint, UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
	})
	store := &files.Store{Client: client, Public: client, Bucket: "test-" + uuid.NewString(), Folder: folder}
	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(store.Bucket)}); err != nil {
		t.Fatal(err)
	}
	return store
}
