package draft

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/bot-loop/ui-qa/testcase"
)

func draftCase(id string) testcase.Case {
	return testcase.Case{
		ID: id, Title: "제목", Audience: testcase.Human, Status: testcase.Draft,
		Source: testcase.Source{Doc: "specs/shop.md"},
	}
}

func TestWriteExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "one.yaml")
	if err := os.WriteFile(path, []byte("사람이 쓴 것"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, []testcase.Case{draftCase("one")}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("오류 %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "사람이 쓴 것" {
		t.Errorf("기존 파일 %q %v", data, err)
	}
}

func TestWriteRollsBack(t *testing.T) {
	invalid := draftCase("two")
	invalid.Title = ""
	for name, second := range map[string]testcase.Case{"existing": draftCase("taken"), "invalid": invalid} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "taken.yaml"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := Write(dir, []testcase.Case{draftCase("one"), second}); err == nil {
				t.Fatal("통과함")
			}
			if _, err := os.Stat(filepath.Join(dir, "one.yaml")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("one.yaml이 남음: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "taken.yaml")); err != nil {
				t.Errorf("기존 파일이 지워짐: %v", err)
			}
		})
	}
}
