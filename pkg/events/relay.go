package events

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	relayBatch     = 20
	publishTimeout = 5 * time.Second
)

// Publisher sends one event body to the message broker.
type Publisher interface {
	Publish(ctx context.Context, eventType string, body []byte) error
}

// SNS publishes to one topic. Queues filter on the event_type attribute.
type SNS struct {
	Client   *sns.Client
	TopicARN string
}

// Publish sends the event.
func (s SNS) Publish(ctx context.Context, eventType string, body []byte) error {
	_, err := s.Client.Publish(ctx, &sns.PublishInput{
		TopicArn: aws.String(s.TopicARN),
		Message:  aws.String(string(body)),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"event_type": {DataType: aws.String("String"), StringValue: aws.String(eventType)},
		},
	})
	return err
}

// Relay moves saved events to the broker. Several copies may run at once.
type Relay struct {
	Pool      *pgxpool.Pool
	Publisher Publisher
	Log       *slog.Logger
	Interval  time.Duration // pause when nothing is waiting; default 1s
}

// Run publishes until ctx ends.
func (r *Relay) Run(ctx context.Context) {
	interval := r.Interval
	if interval <= 0 {
		interval = time.Second
	}
	for ctx.Err() == nil {
		n, err := r.Once(ctx)
		if err != nil && ctx.Err() == nil {
			r.Log.ErrorContext(ctx, "event relay failed", "error", err)
		}
		if n == relayBatch {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
}

// Once publishes one batch and returns how many events it tried. A crash after
// publishing but before commit sends an event twice; the receiver skips it.
func (r *Relay) Once(ctx context.Context) (int, error) {
	tried := 0
	err := pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		type row struct {
			ID       uuid.UUID
			Type     string
			Body     []byte
			Attempts int
		}
		rows, err := tx.Query(ctx, `
			SELECT id, event_type, body, attempts FROM event_outbox
			WHERE published_at IS NULL AND next_attempt_at <= now()
			ORDER BY created_at
			LIMIT $1 FOR UPDATE SKIP LOCKED`, relayBatch)
		if err != nil {
			return err
		}
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
		if err != nil {
			return err
		}
		for _, e := range batch {
			tried++
			if err := r.publish(ctx, e.Type, e.Body); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// Wait 2s, 4s, 8s ... up to about 5 minutes, and never give up.
				r.Log.ErrorContext(ctx, "event not published", "event_id", e.ID,
					"event_type", e.Type, "attempts", e.Attempts+1, "error", err)
				wait := min(time.Duration(1<<min(e.Attempts+1, 10))*time.Second, 5*time.Minute)
				if _, err := tx.Exec(ctx, `UPDATE event_outbox
					SET attempts = attempts + 1, next_attempt_at = now() + $2::interval WHERE id = $1`,
					e.ID, fmt.Sprintf("%d seconds", int(wait.Seconds()))); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx,
				`UPDATE event_outbox SET published_at = now() WHERE id = $1`, e.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return tried, err
}

func (r *Relay) publish(ctx context.Context, eventType string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return r.Publisher.Publish(ctx, eventType, body)
}
