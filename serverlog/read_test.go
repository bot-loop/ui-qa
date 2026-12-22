package serverlog

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodLine = `{"time":"2026-01-02T03:04:05Z","test_id":"","method":"GET","path":"/","status":200,"event":"page.viewed"}`

func writeLog(t *testing.T, text string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "server.jsonl")
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestRead(t *testing.T) {
	t.Run("lines", func(t *testing.T) {
		second := strings.Replace(goodLine, `"test_id":""`, `"test_id":"r.tc.0"`, 1)
		got, err := Read(writeLog(t, goodLine+"\n"+second+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Line != 1 || got[1].Line != 2 || got[1].Raw != second ||
			got[1].TestID != "r.tc.0" || got[1].Method != "GET" || got[1].Path != "/" ||
			got[1].Status != 200 || got[1].Event != "page.viewed" || got[1].Time.IsZero() {
			t.Errorf("Read() = %+v", got)
		}
	})
	t.Run("empty", func(t *testing.T) {
		got, err := Read(writeLog(t, ""))
		if err != nil || len(got) != 0 {
			t.Errorf("Read() = %+v, %v", got, err)
		}
	})
	t.Run("no_file", func(t *testing.T) {
		if _, err := Read(filepath.Join(t.TempDir(), "none")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("err = %v", err)
		}
	})

	bad := map[string]string{
		"truncated":     goodLine + "\n" + goodLine,
		"not_json":      goodLine + "\nlistening\n",
		"blank_line":    goodLine + "\n\n",
		"null_line":     "null\n",
		"missing_field": strings.Replace(goodLine, `"status":200,`, "", 1) + "\n",
		"no_test_id":    strings.Replace(goodLine, `"test_id":"",`, "", 1) + "\n",
		"wrong_type":    strings.Replace(goodLine, `200`, `"200"`, 1) + "\n",
	}
	for name, text := range bad {
		t.Run(name, func(t *testing.T) {
			if got, err := Read(writeLog(t, text)); err == nil {
				t.Errorf("Read() = %+v, want error", got)
			}
		})
	}
}
