package authz

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/auth"
)

const policy = `package rentora.permissions
import rego.v1
permissions contains {"method": "GET", "path": "/v1/invoices/:id", "roles": ["org-owner"]}
permissions contains {"method": "POST", "path": "/v1/orgs/:id/verify", "roles": ["platform-admin"]}
permissions contains {"method": "POST", "path": "/v1/orgs", "roles": ["registered"]}
`

func TestAllow(t *testing.T) {
	a, err := New(context.Background(), policy)
	if err != nil {
		t.Fatal(err)
	}
	org := uuid.New()
	cases := []struct {
		name, method, path string
		p                  auth.Principal
		want               bool
	}{
		{"owner reads invoice", "GET", "/v1/invoices/:id", auth.Principal{OrgID: org, Roles: []string{"org-owner"}}, true},
		{"owner without org", "GET", "/v1/invoices/:id", auth.Principal{Roles: []string{"org-owner"}}, false},
		{"wrong role", "GET", "/v1/invoices/:id", auth.Principal{OrgID: org, Roles: []string{"renter"}}, false},
		{"no role", "GET", "/v1/invoices/:id", auth.Principal{OrgID: org}, false},
		{"wrong method", "DELETE", "/v1/invoices/:id", auth.Principal{OrgID: org, Roles: []string{"org-owner"}}, false},
		{"route not listed", "GET", "/v1/secret", auth.Principal{OrgID: org, Roles: []string{"org-owner", "platform-admin"}}, false},
		{"admin without org", "POST", "/v1/orgs/:id/verify", auth.Principal{Roles: []string{"platform-admin"}}, true},
		{"admin cannot read invoices", "GET", "/v1/invoices/:id", auth.Principal{Roles: []string{"platform-admin"}}, false},
		{"new user creates an org", "POST", "/v1/orgs", auth.Principal{Roles: []string{"registered"}}, true},
		{"new user cannot read invoices", "GET", "/v1/invoices/:id", auth.Principal{Roles: []string{"registered"}}, false},
		{"new user role does not lend its org exemption", "GET", "/v1/invoices/:id", auth.Principal{Roles: []string{"registered", "org-owner"}}, false},
		{"admin role does not lend its org exemption", "GET", "/v1/invoices/:id", auth.Principal{Roles: []string{"platform-admin", "org-owner"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := a.Allow(context.Background(), tc.p, tc.method, tc.path)
			if err != nil || got != tc.want {
				t.Errorf("got %v (%v), want %v", got, err, tc.want)
			}
		})
	}
}

func TestBrokenPolicyStopsStartup(t *testing.T) {
	if _, err := New(context.Background(), "package rentora.permissions\nnot rego"); err == nil {
		t.Error("a broken policy compiled")
	}
}

func TestEmptyPolicyDenies(t *testing.T) {
	a, err := New(context.Background(), "package rentora.permissions\n")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := a.Allow(context.Background(), auth.Principal{OrgID: uuid.New(), Roles: []string{"org-owner"}}, "GET", "/")
	if ok || err != nil {
		t.Errorf("got %v, %v", ok, err)
	}
}

func TestMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a, err := New(context.Background(), policy)
	if err != nil {
		t.Fatal(err)
	}
	call := func(p *auth.Principal) int {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if p != nil {
				c.Request = c.Request.WithContext(auth.With(c.Request.Context(), *p))
			}
		}, Middleware(a, slog.New(slog.NewTextHandler(io.Discard, nil))))
		r.GET("/v1/invoices/:id", func(c *gin.Context) { c.Status(http.StatusOK) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/invoices/42", nil))
		return w.Code
	}
	if got := call(nil); got != 401 {
		t.Errorf("no login: got %d", got)
	}
	if got := call(&auth.Principal{OrgID: uuid.New(), Roles: []string{"renter"}}); got != 403 {
		t.Errorf("wrong role: got %d", got)
	}
	if got := call(&auth.Principal{OrgID: uuid.New(), Roles: []string{"org-owner"}}); got != 200 {
		t.Errorf("owner: got %d", got)
	}
}
