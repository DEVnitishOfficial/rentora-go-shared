package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/requestid"
)

func do(r http.Handler, method, path, body string) (*httptest.ResponseRecorder, apierror.Body) {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var b apierror.Body
	_ = json.Unmarshal(w.Body.Bytes(), &b)
	return w, b
}

func TestErrorsNeverLeakInternals(t *testing.T) {
	var logs bytes.Buffer
	r := NewRouter(slog.New(slog.NewJSONHandler(&logs, nil)), nil)
	r.GET("/panic", func(*gin.Context) { panic("db password is hunter2") })
	r.GET("/fail", func(c *gin.Context) {
		apierror.Abort(c, slog.New(slog.NewJSONHandler(&logs, nil)), errors.New("sql: hunter2"))
	})
	for _, path := range []string{"/panic", "/fail"} {
		w, b := do(r, "GET", path, "")
		if w.Code != 500 || b.Code != apierror.CodeInternal {
			t.Errorf("%s: got %d %+v", path, w.Code, b)
		}
		if strings.Contains(w.Body.String(), "hunter2") {
			t.Errorf("%s leaks internals: %s", path, w.Body)
		}
		if b.RequestID == "" || b.RequestID != w.Header().Get(requestid.Header) {
			t.Errorf("%s: request_id %q does not match the header", path, b.RequestID)
		}
	}
	if !strings.Contains(logs.String(), "hunter2") {
		t.Error("the cause is missing from the logs")
	}
}

func TestUnknownRoute(t *testing.T) {
	r := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if w, b := do(r, "GET", "/nope", ""); w.Code != 404 || b.Code != apierror.CodeNotFound {
		t.Errorf("got %d %+v", w.Code, b)
	}
}

func TestReadiness(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	down := NewRouter(log, map[string]Check{"db": func(context.Context) error { return errors.New("down") }})
	if w, _ := do(down, "GET", "/readyz", ""); w.Code != 503 {
		t.Errorf("db down: got %d", w.Code)
	}
	if w, _ := do(down, "GET", "/healthz", ""); w.Code != 200 {
		t.Errorf("healthz: got %d", w.Code)
	}
	up := NewRouter(log, map[string]Check{"db": func(context.Context) error { return nil }})
	if w, _ := do(up, "GET", "/readyz", ""); w.Code != 200 {
		t.Errorf("db up: got %d", w.Code)
	}
}

func TestBodyLimit(t *testing.T) {
	r := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	var readErr error
	r.POST("/", func(c *gin.Context) { _, readErr = io.ReadAll(c.Request.Body) })
	do(r, "POST", "/", strings.Repeat("x", MaxBodyBytes+1))
	var tooLarge *http.MaxBytesError
	if !errors.As(readErr, &tooLarge) {
		t.Errorf("a large body was accepted: %v", readErr)
	}
}

func TestInboundRequestIDMustBeUUID(t *testing.T) {
	r := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	req := httptest.NewRequest("GET", "/healthz", nil)
	req.Header.Set(requestid.Header, "fake log line")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Header().Get(requestid.Header) == "fake log line" {
		t.Error("an unsafe request ID was reused")
	}
}

func TestRunFinishesOpenRequests(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	started := make(chan struct{})
	h := http.NewServeMux()
	h.HandleFunc("/up", func(http.ResponseWriter, *http.Request) {})
	h.HandleFunc("/slow", func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte("done"))
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- Run(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), addr, h) }()

	for i := 0; ; i++ {
		resp, err := http.Get("http://" + addr + "/up")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if i == 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/slow")
		if err != nil {
			body <- err.Error()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	<-started
	cancel()
	if got := <-body; got != "done" {
		t.Errorf("the open request was cut off: %q", got)
	}
	if err := <-stopped; err != nil {
		t.Errorf("Run: %v", err)
	}
}
