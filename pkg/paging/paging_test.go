package paging

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCutAndContinue(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	place := func(id uuid.UUID) string { return Place("Ravi Kumar", id) }
	rows, next := Cut(ids, 2, place)
	if len(rows) != 2 || next == nil {
		t.Fatalf("got %d rows, next %v", len(rows), next)
	}
	key, id, err := After(next)
	if err != nil || key != "Ravi Kumar" || *id != ids[1] {
		t.Errorf("got %q %v %v", key, id, err)
	}
	if rows, next = Cut(ids, 3, place); len(rows) != 3 || next != nil {
		t.Error("the last page must have no cursor")
	}
}

func TestTimeCursor(t *testing.T) {
	now, id := time.Now().UTC(), uuid.New()
	cursor := base64.RawURLEncoding.EncodeToString([]byte(TimePlace(now, id)))
	at, got, err := AfterTime(&cursor)
	if err != nil || !at.Equal(now) || *got != id {
		t.Errorf("got %v %v %v", at, got, err)
	}
	if at, got, err := AfterTime(nil); at != nil || got != nil || err != nil {
		t.Error("the first page has no cursor")
	}
}

func TestBadCursors(t *testing.T) {
	encode := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, c := range []string{"", "!", encode("x"), encode("x y"), encode("a\x00b " + uuid.NewString())} {
		if _, _, err := After(&c); err == nil {
			t.Errorf("%q was accepted", c)
		}
	}
	c := encode("yesterday " + uuid.NewString())
	if _, _, err := AfterTime(&c); err == nil {
		t.Error("a wrong time was accepted")
	}
}
