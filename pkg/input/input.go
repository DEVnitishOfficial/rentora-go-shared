// Package input tidies what a person typed.
package input

import (
	"strings"

	"github.com/DEVnitishOfficial/rentora-go-shared/pkg/apierror"
)

// Invalid is a 422 about one field.
func Invalid(field, message string) error {
	return apierror.Validation(apierror.FieldError{Field: field, Message: message})
}

// Text trims a required text. Only spaces counts as nothing.
func Text(field, s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", Invalid(field, "is required")
	}
	return s, nil
}

// Optional trims an optional text. Only spaces means "not given".
func Optional(s *string) *string {
	if s == nil {
		return nil
	}
	if t := strings.TrimSpace(*s); t != "" {
		return &t
	}
	return nil
}
