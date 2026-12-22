package main

import (
	"bytes"
	"context"
	"os"
	"testing"
)

func exec(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"unknown"},
		{"report-check"},
		{"report-check", "--run", "../x"},
		{"report-check", "--run", "a", "extra"},
		{"agentdefs"},
		{"heal", "--run", "a", "--base", "HEAD", "--policy", "p"},
		{"heal", "--run", "A", "--base", "HEAD", "--policy", "p", "--launcher", "l"},
		{"tc"},
		{"tc", "format"},
		{"tc", "lint", "extra"},
		{"tc", "lint", "--tc", ""},
		{"run"},
		{"run", "--run", "../x"},
		{"run", "--run", "a", "extra"},
		{"run", "--run", "a", "--tc", ""},
	} {
		if code, _, _ := exec(args...); code != exitUsage {
			t.Errorf("%q: 종료 코드 %d", args, code)
		}
	}
}

// chdir은 testdata의 보고서를 out/<실행 id>/_raw/에 둔 폴더로 옮긴다.
func chdir(t *testing.T, fixture string) {
	t.Helper()
	data, err := os.ReadFile("../../report/testdata/" + fixture + ".json")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("out/r1/_raw", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("out/r1/_raw/report.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
}
