// Package requestid gives every request an ID that appears in logs and in
// error responses, so a customer report can be matched to a log line.
package requestid

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Header carries the request ID between services and back to the caller.
const Header = "X-Request-ID"

type ctxKey struct{}

// Middleware reuses a valid inbound ID or creates one. Anything that is not a
// UUID is replaced, so callers cannot inject text into our logs.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := uuid.Parse(c.GetHeader(Header))
		if err != nil {
			id = uuid.New()
		}
		c.Request = c.Request.WithContext(With(c.Request.Context(), id.String()))
		c.Header(Header, id.String())
		c.Next()
	}
}

// With stores the request ID in ctx.
func With(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// From returns the request ID, or "" when there is none.
func From(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}
