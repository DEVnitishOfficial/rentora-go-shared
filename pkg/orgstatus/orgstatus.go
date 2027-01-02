// Package orgstatus lets a suspended owner look at their data, not change it.
// The property service decides who is suspended and sends org.status_changed.
package orgstatus

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/events"
)

// EventType is the event Handle understands.
const EventType = "org.status_changed"

// Schema creates the table this package uses.
//
//go:embed schema.sql
var Schema string

// Handle is an events.Handler. An older event that arrives late changes nothing.
func Handle(ctx context.Context, tx pgx.Tx, e events.Event) error {
	var data struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil || (data.Status != "verified" && data.Status != "suspended") {
		return fmt.Errorf("orgstatus: %s cannot be understood", e.Type)
	}
	_, err := tx.Exec(ctx, `INSERT INTO org_status (org_id, suspended, changed_at) VALUES ($1, $2, $3)
		ON CONFLICT (org_id) DO UPDATE SET suspended = excluded.suspended, changed_at = excluded.changed_at
		WHERE org_status.changed_at < excluded.changed_at`, e.OrgID, data.Status == "suspended", e.OccurredAt)
	return err
}

// MayChange returns a forbidden error while the org is suspended. tx must be
// limited to the org.
func MayChange(ctx context.Context, tx pgx.Tx) error {
	var suspended bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM org_status WHERE suspended)`).Scan(&suspended); err != nil {
		return err
	}
	if suspended {
		return apierror.New(apierror.CodeForbidden, "your account is suspended, please contact Rentora")
	}
	return nil
}
