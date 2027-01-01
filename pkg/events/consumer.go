package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/database"
)

// Handler applies one event. tx is already limited to the event's org. Do all
// database work with tx, so the work and the "handled" mark are saved together.
type Handler func(ctx context.Context, tx pgx.Tx, e Event) error

// Consumer reads one service's queue.
type Consumer struct {
	Client   *sqs.Client
	QueueURL string
	Pool     *pgxpool.Pool
	Handlers map[string]Handler // by event type
	Log      *slog.Logger
	WaitTime int32 // seconds to wait for messages; default 20
}

// Run reads until ctx ends. An event that fails stays in the queue, is retried,
// and after five tries SQS moves it to the dead-letter queue.
func (c *Consumer) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if _, err := c.Once(ctx); err != nil && ctx.Err() == nil {
			c.Log.ErrorContext(ctx, "queue read failed", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	}
}

// Once reads one batch and returns how many events were handled or skipped.
func (c *Consumer) Once(ctx context.Context) (int, error) {
	wait := c.WaitTime
	if wait == 0 {
		wait = 20
	}
	out, err := c.Client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl: aws.String(c.QueueURL), MaxNumberOfMessages: 10, WaitTimeSeconds: wait,
	})
	if err != nil {
		return 0, err
	}
	done := 0
	for _, m := range out.Messages {
		if err := c.handle(ctx, aws.ToString(m.Body)); err != nil {
			c.Log.ErrorContext(ctx, "event not handled",
				"message_id", aws.ToString(m.MessageId), "error", err)
			continue
		}
		if _, err := c.Client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
			QueueUrl: aws.String(c.QueueURL), ReceiptHandle: m.ReceiptHandle,
		}); err != nil {
			return done, err // it comes back and is skipped as a repeat
		}
		done++
	}
	return done, nil
}

func (c *Consumer) handle(ctx context.Context, body string) error {
	var e Event
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		return fmt.Errorf("events: decode: %w", err)
	}
	if err := e.validate(); err != nil {
		return err
	}
	h, ok := c.Handlers[e.Type]
	if !ok {
		return fmt.Errorf("events: no handler for %q", e.Type)
	}
	return database.InOrg(ctx, c.Pool, e.OrgID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO event_inbox (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, e.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // already handled
		}
		return h(ctx, tx, e)
	})
}
