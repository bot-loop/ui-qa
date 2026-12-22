package serverlog

import (
	"testing"
	"time"
)

func TestLine(t *testing.T) {
	e := Entry{
		Time:   time.Date(2026, 1, 2, 12, 4, 5, 0, time.FixedZone("KST", 9*60*60)),
		TestID: "run.tc.0",
		Method: "GET",
		Path:   "/a\nb",
		Status: 200,
		Event:  "page.viewed",
	}
	got, err := e.Line()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"time":"2026-01-02T03:04:05Z","test_id":"run.tc.0","method":"GET","path":"/a\nb","status":200,"event":"page.viewed"}` + "\n"
	if string(got) != want {
		t.Errorf("Line() = %q, want %q", got, want)
	}
}

func TestLineRejectsUnencodableTime(t *testing.T) {
	e := Entry{Time: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	if b, err := e.Line(); err == nil {
		t.Errorf("Line() = %q, want error", b)
	}
}
