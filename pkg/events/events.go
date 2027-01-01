// Package events passes facts between services without losing or repeating them.
//
// Sender: Save stores the event in the same transaction as the change, and
// Relay publishes it later. Receiver: Consumer skips an event it has already
// handled. Events can arrive out of order, so compare OccurredAt when order
// matters.
package events

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Schema creates the outbox and inbox tables.
//
//go:embed schema.sql
var Schema string

// Event is the envelope every service sends. Data holds IDs, dates and
// amounts, never names, phone numbers or documents.
type Event struct {
	ID         uuid.UUID       `json:"id"`
	Type       string          `json:"type"` // for example "lease.started"
	OrgID      uuid.UUID       `json:"org_id"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

func (e Event) validate() error {
	if e.ID == uuid.Nil || e.Type == "" || e.OrgID == uuid.Nil || e.OccurredAt.IsZero() {
		return errors.New("events: id, type, org_id and occurred_at are required")
	}
	return nil
}

// New creates an event with a fresh ID.
func New(eventType string, orgID uuid.UUID, data any) (Event, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Event{}, fmt.Errorf("events: encode data: %w", err)
	}
	e := Event{ID: uuid.New(), Type: eventType, OrgID: orgID, OccurredAt: time.Now().UTC(), Data: raw}
	return e, e.validate()
}

// Save stores the event. Use the transaction that makes the change, so both
// are kept or neither is.
func Save(ctx context.Context, tx pgx.Tx, e Event) error {
	if err := e.validate(); err != nil {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("events: encode: %w", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO event_outbox (id, event_type, org_id, body) VALUES ($1, $2, $3, $4)`,
		e.ID, e.Type, e.OrgID, body)
	return err
}
