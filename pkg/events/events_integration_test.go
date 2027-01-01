//go:build integration

package events_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/database"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/events"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/testdb"
)

var (
	ctx   = context.Background()
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
)

type fakeBroker struct {
	err  error
	sent []string
}

func (f *fakeBroker) Publish(_ context.Context, eventType string, _ []byte) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, eventType)
	return nil
}

func save(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, after error) events.Event {
	t.Helper()
	e, err := events.New("lease.started", org, map[string]string{"lease_id": uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	err = database.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		if err := events.Save(ctx, tx, e); err != nil {
			return err
		}
		return after
	})
	if !errors.Is(err, after) {
		t.Fatal(err)
	}
	return e
}

func TestIntegration_RolledBackChangeSendsNothing(t *testing.T) {
	pool := testdb.New(t, events.Schema)
	save(t, pool, uuid.New(), errors.New("move-in failed"))
	b := &fakeBroker{}
	if _, err := (&events.Relay{Pool: pool, Publisher: b, Log: quiet}).Once(ctx); err != nil || len(b.sent) != 0 {
		t.Errorf("sent %v, err %v", b.sent, err)
	}
}

func TestIntegration_BrokerDownKeepsTheEvent(t *testing.T) {
	pool := testdb.New(t, events.Schema)
	save(t, pool, uuid.New(), nil)
	b := &fakeBroker{err: errors.New("broker is down")}
	relay := &events.Relay{Pool: pool, Publisher: b, Log: quiet}
	if _, err := relay.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := relay.Once(ctx); err != nil || n != 0 {
		t.Errorf("retried without waiting: %d, %v", n, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE event_outbox SET next_attempt_at = now()`); err != nil {
		t.Fatal(err)
	}
	b.err = nil
	for range 2 { // the second run must not send it again
		if _, err := relay.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.sent) != 1 {
		t.Errorf("sent %d times, want 1", len(b.sent))
	}
}

// The real path: outbox -> SNS -> SQS -> inbox.
func TestIntegration_ThroughSNSAndSQS(t *testing.T) {
	endpoint := os.Getenv("TEST_AWS_ENDPOINT")
	if endpoint == "" {
		t.Fatal("TEST_AWS_ENDPOINT is not set; run `task test:integration`")
	}
	cfg := aws.Config{
		Region: "ap-south-1", BaseEndpoint: &endpoint,
		Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
	}
	topics, queues := sns.NewFromConfig(cfg), sqs.NewFromConfig(cfg)
	name := aws.String("test-" + uuid.NewString())

	topic, err := topics.CreateTopic(ctx, &sns.CreateTopicInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = topics.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: topic.TopicArn}) })
	queue, err := queues.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName:  name,
		Attributes: map[string]string{"VisibilityTimeout": "0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = queues.DeleteQueue(ctx, &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl}) })
	attrs, err := queues.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       queue.QueueUrl,
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := topics.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topic.TopicArn, Protocol: aws.String("sqs"),
		Endpoint: aws.String(attrs.Attributes["QueueArn"]),
		Attributes: map[string]string{
			"RawMessageDelivery": "true",
			"FilterPolicy":       `{"event_type":["lease.started"]}`,
		},
	}); err != nil {
		t.Fatal(err)
	}

	pool := testdb.New(t, events.Schema)
	org := uuid.New()
	sent := save(t, pool, org, nil)
	publisher := events.SNS{Client: topics, TopicARN: aws.ToString(topic.TopicArn)}
	if _, err := (&events.Relay{Pool: pool, Publisher: publisher, Log: quiet}).Once(ctx); err != nil {
		t.Fatal(err)
	}
	// The same event again, as SNS and SQS are allowed to do.
	if _, err := pool.Exec(ctx, `UPDATE event_outbox SET published_at = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := (&events.Relay{Pool: pool, Publisher: publisher, Log: quiet}).Once(ctx); err != nil {
		t.Fatal(err)
	}

	var calls, applied atomic.Int32
	consumer := &events.Consumer{
		Client: queues, QueueURL: aws.ToString(queue.QueueUrl), Pool: pool, Log: quiet, WaitTime: 1,
		Handlers: map[string]events.Handler{"lease.started": func(ctx context.Context, tx pgx.Tx, e events.Event) error {
			if calls.Add(1) == 1 {
				return errors.New("first try fails")
			}
			var current string
			if err := tx.QueryRow(ctx, `SELECT current_setting('app.org_id')`).Scan(&current); err != nil {
				return err
			}
			if e.ID != sent.ID || current != org.String() {
				t.Errorf("wrong event or org: %+v, %s", e, current)
			}
			applied.Add(1)
			return nil
		}},
	}
	handled := 0
	for i := 0; i < 10 && handled < 2; i++ {
		n, err := consumer.Once(ctx)
		if err != nil {
			t.Fatal(err)
		}
		handled += n
	}
	if handled != 2 || applied.Load() != 1 {
		t.Errorf("messages done %d (want 2), applied %d times (want 1)", handled, applied.Load())
	}
}
