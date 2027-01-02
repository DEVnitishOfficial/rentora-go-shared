// Package auth checks Keycloak access tokens and says who is calling.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
)

// Principal is the verified caller. OrgID comes from the signed token only.
// Never read an org from a path, query, header or body.
type Principal struct {
	Subject string
	OrgID   uuid.UUID // uuid.Nil when the caller belongs to no org
	Roles   []string
}

// HasRole reports whether the caller holds the role.
func (p Principal) HasRole(role string) bool { return slices.Contains(p.Roles, role) }

// Config says which tokens to trust.
type Config struct {
	Issuer   string // must equal the token's "iss"
	JWKSURL  string // may be an internal address that differs from Issuer
	Audience string // this service's own audience, such as "rentora-billing"
}

// Verifier validates access tokens.
type Verifier struct{ v *oidc.IDTokenVerifier }

// NewVerifier creates a Verifier. Keys are fetched on first use and cached, so
// a service can start while Keycloak is still starting.
func NewVerifier(ctx context.Context, cfg Config) (*Verifier, error) {
	if cfg.Issuer == "" || cfg.JWKSURL == "" || cfg.Audience == "" {
		return nil, errors.New("auth: Issuer, JWKSURL and Audience are required")
	}
	keys := oidc.NewRemoteKeySet(ctx, cfg.JWKSURL)
	return &Verifier{v: oidc.NewVerifier(cfg.Issuer, keys, &oidc.Config{
		ClientID:             cfg.Audience,
		SupportedSigningAlgs: []string{oidc.RS256, oidc.PS256, oidc.ES256},
	})}, nil
}

type claims struct {
	Type        string `json:"typ"`
	OrgID       string `json:"org_id"`
	RealmAccess struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
}

// Verify checks signature, issuer, audience, expiry and token type.
func (v *Verifier) Verify(ctx context.Context, raw string) (Principal, error) {
	tok, err := v.v.Verify(ctx, raw)
	if err != nil {
		return Principal{}, err
	}
	var c claims
	if err := tok.Claims(&c); err != nil {
		return Principal{}, err
	}
	// Keycloak marks access tokens "Bearer" and ID tokens "ID". An ID token
	// must not work as an API credential.
	if c.Type != "Bearer" {
		return Principal{}, errors.New("auth: not an access token")
	}
	if tok.Subject == "" {
		return Principal{}, errors.New("auth: token has no subject")
	}
	p := Principal{Subject: tok.Subject, Roles: c.RealmAccess.Roles}
	if c.OrgID != "" {
		if p.OrgID, err = uuid.Parse(c.OrgID); err != nil {
			return Principal{}, errors.New("auth: org_id is not a UUID")
		}
	}
	return p, nil
}

type (
	ctxKey   struct{}
	tokenKey struct{}
)

// Middleware rejects a request without a valid bearer token.
func Middleware(v *Verifier, log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		unauthenticated := apierror.New(apierror.CodeUnauthenticated, "please log in")
		scheme, raw, ok := strings.Cut(c.GetHeader("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" {
			apierror.Abort(c, log, unauthenticated)
			return
		}
		p, err := v.Verify(c.Request.Context(), raw)
		if err != nil {
			apierror.Abort(c, log, unauthenticated.WithCause(err))
			return
		}
		ctx := context.WithValue(With(c.Request.Context(), p), tokenKey{}, raw)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// With stores the caller in ctx. Outside tests only Middleware should use it.
func With(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// From returns the caller, and false when the request is not authenticated.
func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// Token returns the caller's own access token, to pass on to another Rentora
// service. It is kept out of Principal so that logging a caller never shows it.
func Token(ctx context.Context) string {
	raw, _ := ctx.Value(tokenKey{}).(string)
	return raw
}
