package logger

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/requestid"
)

func TestHidesPersonalData(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, "renter", slog.LevelInfo)
	l.Info("moved in",
		"phone_number", "9876543210",
		"Aadhaar", "123412341234",
		slog.Group("renter", slog.String("email", "ravi@example.com")),
		"unit", "101",
	)
	out := buf.String()
	for _, leak := range []string{"9876543210", "123412341234", "ravi@example.com"} {
		if strings.Contains(out, leak) {
			t.Errorf("log leaks %q: %s", leak, out)
		}
	}
	if !strings.Contains(out, `"unit":"101"`) || !strings.Contains(out, `"service":"renter"`) {
		t.Errorf("normal fields are missing: %s", out)
	}
}

func TestHidesFieldsAddedWithWith(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, "x", slog.LevelInfo).With("token", "abc123").Info("hi")
	if strings.Contains(buf.String(), "abc123") {
		t.Errorf("log leaks the token: %s", buf.String())
	}
}

func TestAddsRequestID(t *testing.T) {
	var buf bytes.Buffer
	ctx := requestid.With(context.Background(), "req-1")
	New(&buf, "x", slog.LevelInfo).InfoContext(ctx, "hi")
	if !strings.Contains(buf.String(), `"request_id":"req-1"`) {
		t.Errorf("request_id is missing: %s", buf.String())
	}
}
