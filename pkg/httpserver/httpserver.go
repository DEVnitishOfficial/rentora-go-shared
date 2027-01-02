// Package httpserver builds the HTTP server every service runs: request IDs,
// safe errors, access logs, health checks, timeouts and a clean shutdown.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/requestid"
)

// MaxBodyBytes limits JSON bodies. Files go to S3 directly, not through here.
const MaxBodyBytes = 1 << 20

const (
	checkTimeout    = 3 * time.Second
	shutdownTimeout = 20 * time.Second
)

// Check reports whether a dependency, such as the database, is usable.
type Check func(context.Context) error

// NewRouter returns a router with the shared middleware and health routes.
//
//	/healthz  the process is running
//	/readyz   every dependency works, so traffic may be sent here
func NewRouter(log *slog.Logger, ready map[string]Check) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	_ = r.SetTrustedProxies(nil) // nil trusts nobody and cannot fail
	r.HandleMethodNotAllowed = false
	r.Use(requestid.Middleware(), accessLog(log), recovery(log), protect())
	r.NoRoute(func(c *gin.Context) {
		apierror.Abort(c, log, apierror.New(apierror.CodeNotFound, "not found"))
	})
	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), checkTimeout)
		defer cancel()
		for name, check := range ready {
			if err := check(ctx); err != nil {
				apierror.Abort(c, log, apierror.New(apierror.CodeUnavailable, "not ready").
					WithCause(fmt.Errorf("%s: %w", name, err)))
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
	return r
}

func accessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		// The route pattern is logged, not the URL: a URL can hold a search
		// by renter name or phone number.
		log.InfoContext(c.Request.Context(), "request",
			"method", c.Request.Method, "route", c.FullPath(),
			"status", c.Writer.Status(), "ms", time.Since(start).Milliseconds())
	}
}

func recovery(log *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, v any) {
		apierror.Abort(c, log, fmt.Errorf("panic: %v", v))
	})
}

func protect() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxBodyBytes)
		c.Next()
	}
}

// Run serves until ctx ends, then lets running requests finish.
func Run(ctx context.Context, log *slog.Logger, addr string, h http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Info("listening", "addr", addr)

	select {
	case err := <-failed:
		return fmt.Errorf("httpserver: %w", err)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil {
		return fmt.Errorf("httpserver: shutdown: %w", err)
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("httpserver: %w", err)
	}
	return nil
}

// Healthy asks the service on this machine whether it is ready. Docker runs it,
// because the image has no shell or curl.
func Healthy(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout+time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+addr+"/readyz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return nil
}
