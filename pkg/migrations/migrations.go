// Package migrations brings a service's tables up to date.
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	_ "github.com/jackc/pgx/v5/stdlib" // the driver goose uses
	"github.com/pressly/goose/v3"
)

// Run applies the SQL files in dir. url is the <service>_owner login, which the
// running service never has.
func Run(ctx context.Context, url string, dir fs.FS) error {
	conn, err := sql.Open("pgx", url)
	if err != nil {
		return errors.New("migrate: the connection URL is not valid") // err may hold the password
	}
	defer func() { _ = conn.Close() }()
	p, err := goose.NewProvider(goose.DialectPostgres, conn, dir)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
