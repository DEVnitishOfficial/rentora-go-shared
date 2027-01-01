// Package authz decides, with OPA, whether a caller's role may use a route.
// It does not decide which rows the caller sees: database.InOrg does that.
package authz

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/auth"
)

//go:embed core.rego
var corePolicy string

// Authorizer evaluates the shared rule with one service's permissions.
type Authorizer struct{ query rego.PreparedEvalQuery }

// New compiles the policy. permissions is the service's rego source:
//
//	package rentora.permissions
//	import rego.v1
//	permissions contains {"method": "GET", "path": "/v1/invoices", "roles": ["org-owner"]}
func New(ctx context.Context, permissions string) (*Authorizer, error) {
	q, err := rego.New(
		rego.Query("data.rentora.authz.allow"),
		rego.Module("core.rego", corePolicy),
		rego.Module("permissions.rego", permissions),
	).PrepareForEval(ctx)
	if err != nil {
		return nil, fmt.Errorf("authz: compile policy: %w", err)
	}
	return &Authorizer{query: q}, nil
}

// Allow reports whether p may call the route. path is the route pattern, such
// as "/v1/invoices/:invoice_id", not the real URL.
func (a *Authorizer) Allow(ctx context.Context, p auth.Principal, method, path string) (bool, error) {
	org := ""
	if p.OrgID != uuid.Nil {
		org = p.OrgID.String()
	}
	roles := make([]any, len(p.Roles))
	for i, r := range p.Roles {
		roles[i] = r
	}
	rs, err := a.query.Eval(ctx, rego.EvalInput(map[string]any{
		"method": method, "path": path, "roles": roles, "org_id": org,
	}))
	if err != nil {
		return false, err
	}
	return rs.Allowed(), nil
}

// Middleware must run after auth.Middleware. Any doubt ends in a refusal.
func Middleware(a *Authorizer, log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, ok := auth.From(c.Request.Context())
		if !ok {
			apierror.Abort(c, log, apierror.New(apierror.CodeUnauthenticated, "please log in"))
			return
		}
		allowed, err := a.Allow(c.Request.Context(), p, c.Request.Method, c.FullPath())
		if err != nil {
			apierror.Abort(c, log, err)
			return
		}
		if !allowed {
			apierror.Abort(c, log, apierror.New(apierror.CodeForbidden, "you do not have access to this"))
			return
		}
		c.Next()
	}
}
