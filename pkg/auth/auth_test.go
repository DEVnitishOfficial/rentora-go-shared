package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

const (
	issuer   = "https://login.example.test/realms/rentora"
	audience = "rentora-billing"
	orgA     = "11111111-1111-4111-8111-111111111111"
)

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func sign(t *testing.T, key any, alg jose.SignatureAlgorithm, c map[string]any) string {
	t.Helper()
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key},
		(&jose.SignerOptions{}).WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(s).Claims(c).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// unsigned builds a token that claims to need no signature ("alg": "none").
func unsigned(t *testing.T, c map[string]any) string {
	t.Helper()
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc(body) + "."
}

func good() map[string]any {
	return map[string]any{
		"iss": issuer, "aud": []string{audience}, "sub": "user-1", "typ": "Bearer",
		"exp": time.Now().Add(time.Minute).Unix(), "org_id": orgA,
		"realm_access": map[string]any{"roles": []string{"org-owner"}},
	}
}

func setup(t *testing.T) (*rsa.PrivateKey, *Verifier) {
	t.Helper()
	key := newKey(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"},
		}})
	}))
	t.Cleanup(srv.Close)
	v, err := NewVerifier(context.Background(), Config{Issuer: issuer, JWKSURL: srv.URL, Audience: audience})
	if err != nil {
		t.Fatal(err)
	}
	return key, v
}

func TestVerifyGoodToken(t *testing.T) {
	key, v := setup(t)
	p, err := v.Verify(context.Background(), sign(t, key, jose.RS256, good()))
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "user-1" || p.OrgID.String() != orgA || !p.HasRole("org-owner") {
		t.Errorf("wrong principal: %+v", p)
	}
}

func TestVerifyRejects(t *testing.T) {
	key, v := setup(t)
	change := func(k string, val any) map[string]any { c := good(); c[k] = val; return c }
	cases := map[string]string{
		"expired":         sign(t, key, jose.RS256, change("exp", time.Now().Add(-time.Hour).Unix())),
		"other issuer":    sign(t, key, jose.RS256, change("iss", "https://evil.test")),
		"other audience":  sign(t, key, jose.RS256, change("aud", "rentora-web")),
		"ID token":        sign(t, key, jose.RS256, change("typ", "ID")),
		"no subject":      sign(t, key, jose.RS256, change("sub", "")),
		"org not a UUID":  sign(t, key, jose.RS256, change("org_id", "mehra")),
		"foreign key":     sign(t, newKey(t), jose.RS256, good()),
		"shared-secret":   sign(t, []byte("0123456789abcdef0123456789abcdef"), jose.HS256, good()),
		"unsigned (none)": unsigned(t, good()),
		"not a token":     "hello",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if p, err := v.Verify(context.Background(), raw); err == nil {
				t.Errorf("accepted: %+v", p)
			}
		})
	}
}

func TestMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, v := setup(t)
	r := gin.New()
	r.Use(Middleware(v, slog.New(slog.NewTextHandler(io.Discard, nil))))
	r.GET("/", func(c *gin.Context) {
		if _, ok := From(c.Request.Context()); !ok {
			t.Error("the handler has no principal")
		}
		c.Status(http.StatusOK)
	})
	tok := sign(t, key, jose.RS256, good())
	for header, want := range map[string]int{
		"": 401, "Bearer": 401, "Bearer ": 401, "Basic " + tok: 401, "Bearer bad": 401, "Bearer " + tok: 200,
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("header %.12q: got %d, want %d", header, w.Code, want)
		}
	}
}
