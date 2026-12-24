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
		{"draft"},
		{"draft", "--spec", "specs/a1.md"},
		{"draft", "--request", "r.json"},
		{"draft", "--spec", "specs/a1.md", "--request", "r.json", "--response", "s.json"},
		{"draft", "--spec", "specs/a1.md", "--request", "r.json", "extra"},
		{"draft", "--spec", "specs/a1.md", "--request", "r.json", "--trigger", "human"},
		{"draft", "--spec", "specs/a1.md", "--response", "s.json", "--trigger", "human"},
		{"draft", "--spec", "specs/a1.md", "--response", "s.json", "--bot-version", "a"},
		{"draft", "--spec", "specs/a1.md", "--response", "s.json", "--bot-version", "a", "--trigger", "cron"},
		{"draft", "--spec", "specs/a1.md", "--response", "s.json", "--bot-version", "a", "--trigger", "human", "--tc", ""},
		{"draft", "--spec", "specs/a1.md", "--response", "s.json", "--bot-version", "a", "--trigger", "human", "--out", ""},
		{"rerun"},
		{"rerun", "--run", "../x"},
		{"rerun", "--run", "a", "extra"},
		{"rerun", "--run", "a", "--expect", ""},
		{"rerun", "--run", "a-r1"},
		{"triage"},
		{"triage", "count"},
		{"triage", "classify"},
		{"triage", "classify", "--run", "../x"},
		{"triage", "classify", "--run", "a", "extra"},
		{"triage", "lint", "extra"},
		{"triage", "lint", "--dir", ""},
		{"triage", "report"},
		{"triage", "report", "--week", "2026-W52"},
		{"triage", "report", "--runs", "runs"},
		{"triage", "report", "--week", "2025-W53", "--runs", "runs"},
		{"triage", "report", "--week", "2026-W52", "--runs", "runs", "extra"},
		{"triage", "report", "--week", "2026-W52", "--runs", "runs", "--dir", ""},
		{"mutate"},
		{"mutate", "--run", "../x"},
		{"mutate", "--run", "a", "extra"},
		{"mutate", "--run", "a", "--expect", ""},
		{"weekly"},
		{"weekly", "--week", "2026-W50"},
		{"weekly", "--runs", "runs"},
		{"weekly", "--week", "2025-W53", "--runs", "runs"},
		{"weekly", "--week", "2026-W50", "--runs", "runs", "extra"},
		{"weekly", "--week", "2026-W50", "--runs", "runs", "--tc", ""},
		{"weekly", "--week", "2026-W50", "--runs", "runs", "--triage", ""},
		{"weekly", "--week", "2026-W50", "--runs", "runs", "--out", ""},
		{"issue-draft"},
		{"env-draft"},
		{"env-draft", "--week", "2026-W50", "--runs", "a", "--repository", "o/r"},
		{"env-draft", "--week", "2026-W50", "--runs", "a", "--container", "o/r"},
		{"env-draft", "--week", "2026-W50", "--container", "o/r", "--repository", "o/r"},
		{"env-draft", "--week", "2026-W50", "--runs", "a", "--container", "o/r", "--repository", "o/r", "extra"},
		{"issue-draft", "--run", "../x", "--tc", "demo-order", "--container", "o/r", "--evidence-url", "u"},
		{"issue-draft", "--run", "a", "--tc", "../x", "--container", "o/r", "--evidence-url", "u"},
		{"issue-draft", "--run", "a", "--tc", "demo-order", "--evidence-url", "u"},
		{"issue-draft", "--run", "a", "--tc", "demo-order", "--container", "o/r"},
		{"issue-draft", "--run", "a", "--tc", "demo-order", "--container", "o/r", "--evidence-url", "u", "extra"},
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
