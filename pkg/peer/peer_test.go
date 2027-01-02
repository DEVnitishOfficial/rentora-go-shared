package peer_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apitest"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/auth"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/peer"
)

// loggedIn runs fn the way a handler runs, after a real token check.
func loggedIn(t *testing.T, fn func(ctx context.Context)) string {
	t.Helper()
	login := apitest.NewLogin(t, "rentora-renter")
	token := login.Token(uuid.New(), uuid.New(), "org-owner")
	r := gin.New()
	r.GET("/", auth.Middleware(login.Verifier, slog.New(slog.NewTextHandler(io.Discard, nil))), func(c *gin.Context) { fn(c.Request.Context()) })
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(httptest.NewRecorder(), req)
	return token
}

func TestPassesOnTheCallersLogin(t *testing.T) {
	var sent string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"room_number":"101"}`))
	}))
	defer other.Close()
	var out struct {
		Number string `json:"room_number"`
	}
	token := loggedIn(t, func(ctx context.Context) {
		if err := peer.Service(other.URL).Get(ctx, "/v1/units/1", &out); err != nil {
			t.Error(err)
		}
	})
	if sent != "Bearer "+token || out.Number != "101" {
		t.Errorf("sent %q, got %q", sent, out.Number)
	}
}

func TestProblems(t *testing.T) {
	elsewhere := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	defer target.Close()
	status := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(status)
	}))
	defer other.Close()
	for s, want := range map[int]apierror.Code{
		200: apierror.CodeUnavailable, // no JSON
		302: apierror.CodeUnavailable, 401: apierror.CodeUnauthenticated,
		403: apierror.CodeUnavailable, 404: apierror.CodeNotFound, 500: apierror.CodeUnavailable,
	} {
		status = s
		var e *apierror.Error
		if err := peer.Service(other.URL).Get(t.Context(), "/", &struct{}{}); !errors.As(err, &e) || e.Code != want {
			t.Errorf("%d: got %v, want %s", s, err, want)
		}
	}
	if elsewhere != 0 {
		t.Error("the login was sent to another address")
	}
	var e *apierror.Error
	if err := peer.Service("http://127.0.0.1:1").Get(t.Context(), "/", nil); !errors.As(err, &e) || e.Code != apierror.CodeUnavailable {
		t.Errorf("service down: got %v", err)
	}
}
