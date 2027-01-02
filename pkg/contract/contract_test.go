package contract_test

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apitest"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/contract"
)

const spec = `
openapi: 3.0.3
info: { title: Test, version: 0.1.0 }
paths:
  /v1/rooms/{room_id}:
    patch:
      x-allowed-roles: [org-owner]
      parameters: [{ name: room_id, in: path, required: true, schema: { type: string, format: uuid } }]
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [number]
              properties:
                number: { type: string, minLength: 1, maxLength: 5 }
                rent_paise: { type: integer, minimum: 1 }
      responses: { '204': { description: Saved }, default: { description: Error } }
  /v1/forgotten:
    get:
      responses: { '204': { description: Nobody may call this }, default: { description: Error } }
  /v1/public/rooms:
    get:
      security: []
      responses: { '204': { description: Open to all }, default: { description: Error } }
`

func TestGuard(t *testing.T) {
	c, err := contract.Load([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	login := apitest.NewLogin(t, "rentora-test")
	checks, err := c.Guard(t.Context(), slog.New(slog.NewTextHandler(io.Discard, nil)), login.Verifier)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	done := func(g *gin.Context) { g.AbortWithStatus(http.StatusNoContent) }
	g := r.Group("", checks...)
	g.PATCH("/v1/rooms/:room_id", done)
	g.GET("/v1/forgotten", done)
	g.GET("/v1/public/rooms", done)
	g.GET("/v1/not-in-contract", done)
	a := &apitest.API{T: t, Handler: r, Contract: c, Login: login}

	owner, admin := login.Token(uuid.New(), uuid.New(), "org-owner"), login.Token(uuid.New(), uuid.Nil, "platform-admin")
	room, good := "/v1/rooms/"+uuid.NewString(), apitest.Obj{"number": "101"}
	for _, tc := range []struct {
		name, token, method, path string
		body                      any
		status                    int
		problems                  string
	}{
		{"owner", owner, "PATCH", room, good, 204, ""},
		{"no login", "", "PATCH", room, good, 401, ""},
		{"wrong role", admin, "PATCH", room, good, 403, ""},
		{"roles forgotten in the contract", owner, "GET", "/v1/forgotten", nil, 403, ""},
		{"route missing in the contract", owner, "GET", "/v1/not-in-contract", nil, 403, ""},
		{"public", "", "GET", "/v1/public/rooms", nil, 204, ""},
		{"impossible ID", owner, "PATCH", "/v1/rooms/1", good, 404, ""},
		{"broken JSON", owner, "PATCH", room, `{"number":`, 400, ""},
		{"null byte", owner, "PATCH", room, apitest.Obj{"number": "1\x00"}, 400, ""},
		{"every wrong field is named", owner, "PATCH", room, apitest.Obj{"rent_paise": 0}, 422, "number is required; rent_paise must be 1 or more"},
		{"too long", owner, "PATCH", room, apitest.Obj{"number": strings.Repeat("1", 6)}, 422, "number must have at most 5 characters"},
	} {
		if got := a.Call(tc.token, tc.method, tc.path, tc.body); got.Status != tc.status || got.Problems() != tc.problems {
			t.Errorf("%s: got %d %q, want %d %q", tc.name, got.Status, got.Problems(), tc.status, tc.problems)
		}
	}
}
