package config

import (
	"strings"
	"testing"
	"time"
)

func TestReportsEveryProblemWithoutValues(t *testing.T) {
	env := map[string]string{"TIMEOUT": "secret-value", "EMPTY": ""}
	l := &Loader{lookup: func(k string) (string, bool) { v, ok := env[k]; return v, ok }}
	l.Required("EMPTY")
	l.Required("MISSING")
	l.Duration("TIMEOUT", time.Second)
	err := l.Err()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"EMPTY", "MISSING", "TIMEOUT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s is not reported: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "secret-value") {
		t.Errorf("error leaks a value: %v", err)
	}
}

func TestFallbacks(t *testing.T) {
	l := &Loader{lookup: func(string) (string, bool) { return "", false }}
	if l.Optional("A", "x") != "x" || l.Duration("B", time.Minute) != time.Minute || l.Err() != nil {
		t.Error("fallbacks are not used")
	}
}
