// Package apierror defines the one error body every Rentora API returns.
package apierror

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/requestid"
)

// Code is the stable value clients branch on.
type Code string

// Every code an API can return.
const (
	CodeInvalidRequest   Code = "invalid_request"
	CodeUnauthenticated  Code = "unauthenticated"
	CodeForbidden        Code = "forbidden"
	CodeNotFound         Code = "not_found"
	CodeConflict         Code = "conflict"
	CodeTooLarge         Code = "too_large"
	CodeValidationFailed Code = "validation_failed"
	CodeRateLimited      Code = "rate_limited"
	CodeInternal         Code = "internal"
	CodeUnavailable      Code = "unavailable"
)

var statuses = map[Code]int{
	CodeInvalidRequest:   http.StatusBadRequest,
	CodeUnauthenticated:  http.StatusUnauthorized,
	CodeForbidden:        http.StatusForbidden,
	CodeNotFound:         http.StatusNotFound,
	CodeConflict:         http.StatusConflict,
	CodeTooLarge:         http.StatusRequestEntityTooLarge,
	CodeValidationFailed: http.StatusUnprocessableEntity,
	CodeRateLimited:      http.StatusTooManyRequests,
	CodeInternal:         http.StatusInternalServerError,
	CodeUnavailable:      http.StatusServiceUnavailable,
}

// FieldError points at one wrong input field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error is safe to show to the caller. Put internal detail in Cause.
type Error struct {
	Code    Code
	Message string
	Fields  []FieldError
	Cause   error
}

// New creates an error that is safe to show to the caller.
func New(code Code, message string) *Error { return &Error{Code: code, Message: message} }

// Validation creates a 422 naming the wrong fields.
func Validation(fields ...FieldError) *Error {
	return &Error{Code: CodeValidationFailed, Message: "some fields are not valid", Fields: fields}
}

// WithCause attaches the internal error. It is logged, never sent.
func (e *Error) WithCause(err error) *Error {
	out := *e
	out.Cause = err
	return &out
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.Cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

// Status returns the HTTP status for the code.
func (e *Error) Status() int {
	if s, ok := statuses[e.Code]; ok {
		return s
	}
	return http.StatusInternalServerError
}

// Body is the JSON the caller receives.
type Body struct {
	Code        Code         `json:"code"`
	Message     string       `json:"message"`
	RequestID   string       `json:"request_id"`
	FieldErrors []FieldError `json:"field_errors,omitempty"`
}

// Abort logs err and sends it. An error that is not an *Error becomes a plain
// 500, so database or AWS text never reaches the caller.
func Abort(c *gin.Context, log *slog.Logger, err error) {
	ctx := c.Request.Context()
	var e *Error
	if !errors.As(err, &e) {
		e = New(CodeInternal, "something went wrong").WithCause(err)
	}
	switch {
	case e.Status() >= http.StatusInternalServerError:
		log.ErrorContext(ctx, "request failed", "code", e.Code, "error", e.Error())
	case e.Cause != nil:
		log.WarnContext(ctx, "request rejected", "code", e.Code, "error", e.Error())
	}
	c.AbortWithStatusJSON(e.Status(), Body{
		Code:        e.Code,
		Message:     e.Message,
		RequestID:   requestid.From(ctx),
		FieldErrors: e.Fields,
	})
}
