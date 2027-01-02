package input

import "testing"

func TestTrims(t *testing.T) {
	if s, err := Text("name", "  Ravi "); s != "Ravi" || err != nil {
		t.Errorf("got %q, %v", s, err)
	}
	if _, err := Text("name", " \n "); err == nil {
		t.Error("only spaces was accepted")
	}
	spaces, note := "  ", " hi "
	if Optional(nil) != nil || Optional(&spaces) != nil || *Optional(&note) != "hi" {
		t.Error("optional text is not trimmed")
	}
}
