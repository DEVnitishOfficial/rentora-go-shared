// Package contract turns an OpenAPI document into the checks every request
// passes: who is calling, whether their role may do this, and whether the input
// is valid. Nothing is listed twice, so the code cannot drift from the contract.
package contract

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/auth"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/authz"
)

// Contract is a parsed OpenAPI document, looked up by method and gin path.
type Contract struct{ routes map[string]*routers.Route }

var pathParam = regexp.MustCompile(`\{(\w+)\}`)

// The library keeps formats in one shared map, so this is done once, at start.
func init() {
	openapi3.DefineStringFormatValidator("uuid", openapi3.NewCallbackValidator(func(s string) error {
		if len(s) != 36 { // uuid.Parse also takes other spellings
			return errors.New("not a UUID")
		}
		_, err := uuid.Parse(s)
		return err
	}))
	// The library looks at the shape only, and would take 31 February.
	openapi3.DefineStringFormatValidator("date", openapi3.NewCallbackValidator(func(s string) error {
		_, err := time.Parse(time.DateOnly, s)
		return err
	}))
	openapi3.DefineStringFormatValidator("email", openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForEmail))
}

// Load reads the contract.
func Load(raw []byte) (*Contract, error) {
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		return nil, fmt.Errorf("contract: %w", err)
	}
	c := &Contract{routes: map[string]*routers.Route{}}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			c.routes[method+" "+pathParam.ReplaceAllString(path, ":$1")] = &routers.Route{
				Spec: doc, Path: path, PathItem: item, Method: method, Operation: op,
			}
		}
	}
	return c, nil
}

// Route returns the operation, or nil when the contract does not have it.
func (c *Contract) Route(method, ginPath string) *routers.Route { return c.routes[method+" "+ginPath] }

// isPublic is true only when the contract says "security: []".
func (c *Contract) isPublic(method, ginPath string) bool {
	r := c.Route(method, ginPath)
	return r != nil && r.Operation.Security != nil && len(*r.Operation.Security) == 0
}

// Permissions writes x-allowed-roles as the policy that OPA evaluates. An
// operation without roles is left out, and is therefore refused.
func (c *Contract) Permissions() (string, error) {
	var b strings.Builder
	b.WriteString("package rentora.permissions\nimport rego.v1\n")
	for key, r := range c.routes {
		roles, _ := r.Operation.Extensions["x-allowed-roles"].([]any)
		if len(roles) == 0 {
			continue
		}
		method, path, _ := strings.Cut(key, " ")
		quoted := make([]string, len(roles))
		for i, role := range roles {
			name, ok := role.(string)
			if !ok {
				return "", fmt.Errorf("contract: x-allowed-roles of %s is not a list of names", key)
			}
			quoted[i] = fmt.Sprintf("%q", name)
		}
		fmt.Fprintf(&b, "permissions contains {\"method\": %q, \"path\": %q, \"roles\": [%s]}\n",
			method, path, strings.Join(quoted, ", "))
	}
	return b.String(), nil
}

// Guard returns the checks to put before every route, in this order: login,
// role, input. Routes the contract opens to all skip the first two.
func (c *Contract) Guard(ctx context.Context, log *slog.Logger, verifier *auth.Verifier) ([]gin.HandlerFunc, error) {
	permissions, err := c.Permissions()
	if err != nil {
		return nil, err
	}
	policy, err := authz.New(ctx, permissions)
	if err != nil {
		return nil, err
	}
	//nolint:contextcheck // each check uses the context of its request
	return []gin.HandlerFunc{
		c.unlessPublic(auth.Middleware(verifier, log)), c.unlessPublic(authz.Middleware(policy, log)), c.validate(log),
	}, nil
}

func (c *Contract) unlessPublic(check gin.HandlerFunc) gin.HandlerFunc {
	return func(g *gin.Context) {
		if c.isPublic(g.Request.Method, g.FullPath()) {
			g.Next()
			return
		}
		check(g)
	}
}
