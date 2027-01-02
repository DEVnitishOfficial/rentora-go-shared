package clock

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDateOf(t *testing.T) {
	for at, want := range map[string]string{
		"2027-01-14T18:29:59Z": "2027-01-14", // one second before midnight in India
		"2027-01-14T18:30:00Z": "2027-01-15",
	} {
		moment, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := DateOf(moment); got.Format(time.DateOnly) != want || got.Location() != time.UTC {
			t.Errorf("%s: got %s, want %s", at, got, want)
		}
	}
}

func TestPretend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today")
	today := Pretend(path)
	if !today().Equal(Today()) {
		t.Error("without a file it is the real date")
	}
	for content, want := range map[string]string{"2027-02-10\n": "2027-02-10", "tomorrow": Today().Format(time.DateOnly), "": Today().Format(time.DateOnly)} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := today().Format(time.DateOnly); got != want {
			t.Errorf("%q: got %s, want %s", content, got, want)
		}
	}
	if !Pretend("")().Equal(Today()) {
		t.Error("no path means the real date")
	}
}
