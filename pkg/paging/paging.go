// Package paging cuts long lists into pages. A cursor holds the place of the
// last row, so a page stays right when rows are added in the meantime.
package paging

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/input"
)

var errCursor = input.Invalid("cursor", "is not valid")

// Size is the page size to use.
func Size(limit *int) int {
	if limit == nil {
		return 25
	}
	return *limit
}

// Cut takes rows read with a limit of one more than asked for. It removes the
// extra row and returns the next cursor, or nil on the last page.
func Cut[T any](rows []T, limit int, place func(T) string) ([]T, *string) {
	if len(rows) <= limit {
		return rows, nil
	}
	rows = rows[:limit]
	next := base64.RawURLEncoding.EncodeToString([]byte(place(rows[limit-1])))
	return rows, &next
}

// Place is where a row stands in a list sorted by key, then ID.
func Place(key string, id uuid.UUID) string { return key + " " + id.String() }

// TimePlace is Place for a list sorted by time.
func TimePlace(t time.Time, id uuid.UUID) string { return Place(t.Format(time.RFC3339Nano), id) }

// After reads a cursor made with Place. The ID is nil on the first page.
func After(cursor *string) (string, *uuid.UUID, error) {
	if cursor == nil {
		return "", nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*cursor)
	if err != nil || strings.ContainsRune(string(raw), 0) {
		return "", nil, errCursor
	}
	at := strings.LastIndexByte(string(raw), ' ')
	if at < 0 {
		return "", nil, errCursor
	}
	id, err := uuid.Parse(string(raw[at+1:]))
	if err != nil {
		return "", nil, errCursor
	}
	return strings.ToValidUTF8(string(raw[:at]), ""), &id, nil
}

// AfterTime reads a cursor made with TimePlace. Both are nil on the first page.
func AfterTime(cursor *string) (*time.Time, *uuid.UUID, error) {
	key, id, err := After(cursor)
	if err != nil || id == nil {
		return nil, nil, err
	}
	t, err := time.Parse(time.RFC3339Nano, key)
	if err != nil {
		return nil, nil, errCursor
	}
	return &t, id, nil
}
