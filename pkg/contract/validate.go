package contract

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
)

// validate refuses input that breaks the contract and names every wrong field.
func (c *Contract) validate(log *slog.Logger) gin.HandlerFunc {
	return func(g *gin.Context) {
		route := c.Route(g.Request.Method, g.FullPath())
		if route == nil {
			apierror.Abort(g, log, fmt.Errorf("contract: no operation for %s %s", g.Request.Method, g.FullPath()))
			return
		}
		params := map[string]string{}
		for _, p := range g.Params {
			params[p.Key] = p.Value
		}
		err := openapi3filter.ValidateRequest(g.Request.Context(), &openapi3filter.RequestValidationInput{
			Request: g.Request, PathParams: params, Route: route,
			Options: &openapi3filter.Options{
				MultiError: true, SkipSettingDefaults: true, KeepValidatedValue: true,
				AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, // done before this
			},
		})
		if err == nil {
			err = refuseNullBytes(g.Request)
		}
		if err != nil {
			apierror.Abort(g, log, explain(err))
			return
		}
		g.Next()
	}
}

// refuseNullBytes stops text that PostgreSQL cannot store.
func refuseNullBytes(r *http.Request) error {
	bad := strings.Contains(r.URL.RawQuery, "%00")
	if v, ok := r.Body.(interface{ ValidatedValue() any }); ok {
		bad = bad || hasNullByte(v.ValidatedValue())
	}
	if bad {
		return apierror.New(apierror.CodeInvalidRequest, "the text contains a character that is not allowed")
	}
	return nil
}

func hasNullByte(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.ContainsRune(v, 0)
	case []any:
		return slices.ContainsFunc(v, hasNullByte)
	case map[string]any:
		for _, item := range v {
			if hasNullByte(item) {
				return true
			}
		}
	}
	return false
}

// explain turns a validation error into the shared error shape.
func explain(err error) error {
	var known *apierror.Error
	if errors.As(err, &known) {
		return known
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return apierror.New(apierror.CodeTooLarge, "the request is too large")
	}
	var fields []apierror.FieldError
	notFound, unreadable := false, false
	var walk func(err error, param string)
	walk = func(err error, param string) {
		var multi openapi3.MultiError
		var request *openapi3filter.RequestError
		var schema *openapi3.SchemaError
		switch {
		case errors.As(err, &multi) && !isRequestError(err):
			for _, e := range multi {
				walk(e, param)
			}
		case errors.As(err, &request):
			switch p := request.Parameter; {
			case p != nil && p.In == openapi3.ParameterInPath:
				notFound = true // an ID that cannot exist
			case request.Err == nil || (p == nil && !isSchemaProblem(request.Err)):
				if p != nil {
					fields = append(fields, apierror.FieldError{Field: p.Name, Message: "is required"})
				} else {
					unreadable = true
				}
			case p != nil && !isSchemaProblem(request.Err):
				message := "is not valid"
				if errors.Is(request.Err, openapi3filter.ErrInvalidRequired) {
					message = "is required"
				}
				fields = append(fields, apierror.FieldError{Field: p.Name, Message: message})
			default:
				name := ""
				if p != nil {
					name = p.Name
				}
				walk(request.Err, name)
			}
		case errors.As(err, &schema):
			path := schema.JSONPointer()
			if param != "" {
				path = append([]string{param}, path...)
			}
			fields = append(fields, apierror.FieldError{Field: strings.Join(path, "."), Message: describe(schema)})
		default:
			unreadable = true
		}
	}
	walk(err, "")

	switch {
	case notFound:
		return apierror.New(apierror.CodeNotFound, "not found")
	case unreadable || len(fields) == 0:
		return apierror.New(apierror.CodeInvalidRequest, "the request cannot be read")
	}
	slices.SortFunc(fields, func(a, b apierror.FieldError) int { return strings.Compare(a.Field, b.Field) })
	return apierror.Validation(slices.Compact(fields)...)
}

func isRequestError(err error) bool {
	_, ok := err.(*openapi3filter.RequestError) //nolint:errorlint // the outermost error decides
	return ok
}

func isSchemaProblem(err error) bool {
	var schema *openapi3.SchemaError
	return errors.As(err, &schema)
}

// describe says in plain words what is wrong. It never repeats the value.
func describe(e *openapi3.SchemaError) string {
	s := e.Schema
	switch e.SchemaField {
	case "required":
		return "is required"
	case "minLength":
		if s.MinLength == 1 {
			return "is required"
		}
		return fmt.Sprintf("must have at least %d characters", s.MinLength)
	case "maxLength":
		return fmt.Sprintf("must have at most %d characters", *s.MaxLength)
	case "minimum":
		return fmt.Sprintf("must be %.0f or more", *s.Min)
	case "maximum":
		return fmt.Sprintf("must be %.0f or less", *s.Max)
	case "minItems":
		return fmt.Sprintf("needs at least %d", s.MinItems)
	case "maxItems":
		return fmt.Sprintf("can have at most %d", *s.MaxItems)
	case "uniqueItems":
		return "has the same item twice"
	case "minProperties":
		return "nothing to change"
	case "enum":
		var b bytes.Buffer
		for _, v := range s.Enum {
			if v != nil {
				fmt.Fprintf(&b, ", %v", v)
			}
		}
		return "must be one of: " + strings.TrimPrefix(b.String(), ", ")
	case "type", "nullable":
		return "has the wrong type"
	}
	return "is not in the right format"
}
