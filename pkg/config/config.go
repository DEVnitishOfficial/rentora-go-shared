// Package config reads settings from the environment and reports every missing
// one at once, so a service never starts half configured.
package config

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// Loader collects problems while settings are read. Call Err at the end.
type Loader struct {
	lookup func(string) (string, bool)
	errs   []error
}

// FromEnv reads from the process environment.
func FromEnv() *Loader { return &Loader{lookup: os.LookupEnv} }

// Required returns the value and records an error when it is missing or empty.
func (l *Loader) Required(key string) string {
	v, _ := l.lookup(key)
	if v == "" {
		l.errs = append(l.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

// Optional returns the value or the fallback.
func (l *Loader) Optional(key, fallback string) string {
	if v, _ := l.lookup(key); v != "" {
		return v
	}
	return fallback
}

// Duration returns a value such as "30s" or the fallback.
func (l *Loader) Duration(key string, fallback time.Duration) time.Duration {
	v, _ := l.lookup(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s must be a duration such as 30s", key))
	}
	return d
}

// Err returns every problem found, or nil. It names keys, never values.
func (l *Loader) Err() error { return errors.Join(l.errs...) }
