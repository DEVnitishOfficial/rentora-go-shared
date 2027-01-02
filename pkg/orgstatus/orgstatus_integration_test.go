//go:build integration

package orgstatus_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/database"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/events"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/orgstatus"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/testdb"
)

func TestIntegration_SuspendedOwnerMayNotChange(t *testing.T) {
	pool := testdb.New(t, orgstatus.Schema)
	mehra, gupta, now := uuid.New(), uuid.New(), time.Now().UTC()
	send := func(status string, at time.Time) error {
		return database.InOrg(t.Context(), pool, mehra, func(tx pgx.Tx) error {
			return orgstatus.Handle(t.Context(), tx, events.Event{
				ID: uuid.New(), Type: orgstatus.EventType, OrgID: mehra, OccurredAt: at, Data: []byte(`{"status":"` + status + `"}`),
			})
		})
	}
	may := func(org uuid.UUID) bool {
		return database.InOrg(t.Context(), pool, org, func(tx pgx.Tx) error { return orgstatus.MayChange(t.Context(), tx) }) == nil
	}
	if !may(mehra) {
		t.Error("a new owner must be able to work")
	}
	if err := send("suspended", now); err != nil || may(mehra) || !may(gupta) {
		t.Errorf("only Mehra is suspended: %v", err)
	}
	if err := send("verified", now.Add(-time.Minute)); err != nil || may(mehra) {
		t.Errorf("an older event must not lift the suspension: %v", err)
	}
	if err := send("verified", now.Add(time.Minute)); err != nil || !may(mehra) {
		t.Errorf("Mehra is verified again: %v", err)
	}
	if err := send("closed", now.Add(time.Hour)); err == nil {
		t.Error("an unknown status was accepted")
	}
}
