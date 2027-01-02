// Package apitest tests a whole service: real contract, real Postgres, and
// logins signed by a stand-in for Keycloak. It is used only from tests.
package apitest

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/auth"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/contract"
)

const issuer = "https://login.test/realms/rentora"

// Obj is a JSON object.
type Obj = map[string]any

// Login signs tokens as Keycloak would.
type Login struct {
	// Verifier trusts this login only.
	Verifier *auth.Verifier

	t        testing.TB
	audience string
	signer   jose.Signer
}

// NewLogin starts a login server for one service.
func NewLogin(t testing.TB, audience string) *Login {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: key.Public(), KeyID: "test", Algorithm: "RS256", Use: "sig"},
		}})
	}))
	t.Cleanup(keys.Close)
	l := &Login{t: t, audience: audience}
	if l.Verifier, err = auth.NewVerifier(t.Context(), auth.Config{Issuer: issuer, JWKSURL: keys.URL, Audience: audience}); err != nil {
		t.Fatal(err)
	}
	l.signer, err = jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Token is an access token. org is uuid.Nil for a person without one.
func (l *Login) Token(user, org uuid.UUID, role string) string {
	l.t.Helper()
	claims := Obj{"typ": "Bearer", "realm_access": Obj{"roles": []string{role}}}
	if org != uuid.Nil {
		claims["org_id"] = org.String()
	}
	raw, err := jwt.Signed(l.signer).Claims(jwt.Claims{
		Issuer: issuer, Subject: user.String(), Audience: jwt.Audience{l.audience},
		Expiry: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
	}).Claims(claims).Serialize()
	if err != nil {
		l.t.Fatal(err)
	}
	return raw
}

// API calls a service and checks every reply against its contract.
type API struct {
	T        testing.TB
	Handler  *gin.Engine
	Contract *contract.Contract
	Login    *Login
}

// Reply is what came back.
type Reply struct {
	Status int
	Body   Obj
	Raw    string
}

// Str reads a text from the reply.
func (r Reply) Str(key string) string { return Str(r.Body, key) }

// Items reads a list from the reply.
func (r Reply) Items() []Obj {
	list, _ := r.Body["items"].([]any)
	out := make([]Obj, len(list))
	for i, v := range list {
		out[i], _ = v.(Obj)
	}
	return out
}

// Problems lists the field errors as "field message; field message".
func (r Reply) Problems() string {
	var out []string
	list, _ := r.Body["field_errors"].([]any)
	for _, v := range list {
		f, _ := v.(Obj)
		out = append(out, Str(f, "field")+" "+Str(f, "message"))
	}
	return strings.Join(out, "; ")
}

// Str reads a text from a JSON object.
func Str(o Obj, key string) string { s, _ := o[key].(string); return s }

// Call sends body as JSON, or as it is when it is a string. headers are pairs.
func (a *API) Call(token, method, path string, body any, headers ...string) Reply {
	a.T.Helper()
	var in io.Reader = http.NoBody
	switch b := body.(type) {
	case nil:
	case string:
		in = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			a.T.Fatal(err)
		}
		in = bytes.NewReader(raw)
	}
	req := httptest.NewRequestWithContext(a.T.Context(), method, path, in)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for pair := range slices.Chunk(headers, 2) {
		req.Header.Set(pair[0], pair[1])
	}
	w := httptest.NewRecorder()
	a.Handler.ServeHTTP(w, req)

	out := Reply{Status: w.Code, Raw: w.Body.String()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.Body) // 204 has no body
	a.check(req, w)
	return out
}

// Want is Call, and stops the test on another status.
func (a *API) Want(status int, token, method, path string, body any, headers ...string) Reply {
	a.T.Helper()
	r := a.Call(token, method, path, body, headers...)
	if r.Status != status {
		a.T.Fatalf("%s %s: got %d, want %d: %s", method, path, r.Status, status, r.Raw)
	}
	return r
}

func (a *API) check(req *http.Request, w *httptest.ResponseRecorder) {
	a.T.Helper()
	for _, info := range a.Handler.Routes() {
		if info.Method != req.Method || !matches(info.Path, req.URL.Path) {
			continue
		}
		route := a.Contract.Route(info.Method, info.Path)
		if route == nil {
			return // health checks
		}
		err := openapi3filter.ValidateResponse(a.T.Context(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: route},
			Status:                 w.Code, Header: w.Header(), Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())),
			Options: &openapi3filter.Options{IncludeResponseStatus: true, MultiError: true},
		})
		if err != nil {
			a.T.Errorf("%s %s: the reply breaks the contract: %v", req.Method, req.URL.Path, err)
		}
		return
	}
}

func matches(pattern, path string) bool {
	p, q := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(p) != len(q) {
		return false
	}
	for i := range p {
		if p[i] != q[i] && !strings.HasPrefix(p[i], ":") {
			return false
		}
	}
	return true
}

// CheckGuards tries every route with everyone who must not use it, and returns
// how many routes need a login.
func (a *API) CheckGuards() int {
	a.T.Helper()
	tokens := map[string]string{
		"registered":     a.Login.Token(uuid.New(), uuid.Nil, "registered"),
		"org-owner":      a.Login.Token(uuid.New(), uuid.New(), "org-owner"),
		"platform-admin": a.Login.Token(uuid.New(), uuid.Nil, "platform-admin"),
		"renter":         a.Login.Token(uuid.New(), uuid.New(), "renter"), // a role from the future
	}
	guarded := 0
	for _, r := range a.Handler.Routes() {
		if r.Path == "/healthz" || r.Path == "/readyz" || strings.HasPrefix(r.Path, "/v1/public/") {
			continue
		}
		parts := strings.Split(r.Path, "/")
		for i, p := range parts {
			if strings.HasPrefix(p, ":") {
				parts[i] = uuid.NewString()
			}
		}
		path := strings.Join(parts, "/")
		guarded++
		a.Want(http.StatusUnauthorized, "", r.Method, path, nil)
		a.Want(http.StatusUnauthorized, tokens["org-owner"]+"x", r.Method, path, nil)
		allowed, _ := a.Contract.Route(r.Method, r.Path).Operation.Extensions["x-allowed-roles"].([]any)
		for role, token := range tokens {
			if !slices.Contains(allowed, any(role)) {
				a.Want(http.StatusForbidden, token, r.Method, path, nil)
			}
		}
	}
	return guarded
}
