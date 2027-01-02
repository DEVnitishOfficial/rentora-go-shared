// Package peer asks another Rentora service a question for the person who is
// calling. It passes on their own login, so the other service applies its own
// checks and no service holds a key that opens everything.
package peer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/auth"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/requestid"
)

const (
	timeout  = 5 * time.Second
	maxReply = 1 << 20
)

var client = &http.Client{
	Timeout: timeout,
	// The login must never travel on to another address.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Service is another service's private address, such as "http://property:8080".
type Service string

// Get reads path into out. What does not exist for this person is a not_found
// error; any trouble with the service itself is "unavailable".
func (s Service) Get(ctx context.Context, path string, out any) error {
	unavailable := apierror.New(apierror.CodeUnavailable, "please try again in a moment")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(string(s), "/")+path, nil)
	if err != nil {
		return unavailable.WithCause(err)
	}
	req.Header.Set("Authorization", "Bearer "+auth.Token(ctx))
	req.Header.Set(requestid.Header, requestid.From(ctx))
	res, err := client.Do(req)
	if err != nil {
		return unavailable.WithCause(err)
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(res.Body, maxReply)).Decode(out); err != nil {
			return unavailable.WithCause(fmt.Errorf("peer: decode: %w", err))
		}
		return nil
	case http.StatusNotFound:
		return apierror.New(apierror.CodeNotFound, "not found")
	case http.StatusUnauthorized: // the login ended between the two checks
		return apierror.New(apierror.CodeUnauthenticated, "please log in")
	}
	return unavailable.WithCause(fmt.Errorf("peer: %s answered %d", req.URL.Host, res.StatusCode))
}
