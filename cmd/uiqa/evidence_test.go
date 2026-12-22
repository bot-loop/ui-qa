package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// evidenceRun은 첨부가 있는 보고서와 judge가 쓴 결과가 있는 폴더로 옮긴다.
func evidenceRun(t *testing.T, server string, attachments ...string) {
	t.Helper()
	t.Chdir(t.TempDir())
	list := []any{}
	for _, name := range attachments {
		writeFile(t, "out/r1/_raw/artifacts/"+name, name)
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, map[string]any{"name": name, "path": wd + "/out/r1/_raw/artifacts/" + name})
	}
	data, err := json.Marshal(map[string]any{
		"config": map[string]any{"version": "1.66.1", "webServer": map[string]any{"url": server}},
		"suites": []any{map[string]any{"specs": []any{map[string]any{"title": "t", "file": "a.spec.ts", "tests": []any{map[string]any{
			"expectedStatus": "passed",
			"annotations":    []any{map[string]any{"type": "tc", "description": "demo-open"}},
			"results":        []any{map[string]any{"status": "passed", "attachments": list}},
		}}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "out/r1/_raw/report.json", string(data))
	writeFile(t, "out/r1/_raw/server.jsonl", openLine)
	if code, _, stderr := exec("judge", "--run", "r1"); code != exitOK {
		t.Fatalf("judge %d: %s", code, stderr)
	}
}

const loopback = "http://127.0.0.1:20930/healthz"

func TestEvidenceCommand(t *testing.T) {
	evidenceRun(t, loopback, "trace", "video")
	code, stdout, stderr := exec("evidence", "--run", "r1")
	if code != exitOK || !strings.Contains(stdout, "demo-open 파일 4개, 없음 0개\n") {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	log, err := os.ReadFile("out/r1/demo-open/server-log.jsonl")
	if err != nil || string(log) != openLine {
		t.Errorf("서버 로그 %q, %v", log, err)
	}
	// 다시 실행하면 앞의 증거를 덮지 않는다.
	if code, _, _ := exec("evidence", "--run", "r1"); code != exitStore {
		t.Errorf("두 번째 실행 %d", code)
	}
}

func TestEvidenceCommandExitCodes(t *testing.T) {
	t.Run("incomplete", func(t *testing.T) {
		evidenceRun(t, loopback, "trace")
		code, stdout, stderr := exec("evidence", "--run", "r1")
		if code != exitStore || !strings.Contains(stdout, "::warning::demo-open video.webm 없음\n") {
			t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
		}
	})
	t.Run("not_loopback", func(t *testing.T) {
		evidenceRun(t, "http://example.com/healthz", "trace", "video")
		if code, _, stderr := exec("evidence", "--run", "r1"); code != exitUndecidable {
			t.Errorf("종료 코드 %d: %s", code, stderr)
		}
	})
	for name, change := range map[string]func() error{
		"no_results":     func() error { return os.Remove(resultsPath) },
		"broken_results": func() error { return os.WriteFile(resultsPath, []byte("{"), 0o600) },
		"other_run": func() error {
			data, err := os.ReadFile(resultsPath)
			if err != nil {
				return err
			}
			return os.WriteFile(resultsPath, bytes.Replace(data, []byte(`"r1"`), []byte(`"r2"`), 1), 0o600)
		},
		"no_report": func() error { return os.Remove("out/r1/_raw/report.json") },
	} {
		t.Run(name, func(t *testing.T) {
			evidenceRun(t, loopback, "trace", "video")
			if err := change(); err != nil {
				t.Fatal(err)
			}
			if code, _, stderr := exec("evidence", "--run", "r1"); code != exitUndecidable {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
		})
	}
}

func TestEvidenceCommandUsage(t *testing.T) {
	for _, args := range [][]string{
		{"evidence"},
		{"evidence", "--run", "../r1"},
		{"evidence", "--run", "r1", "extra"},
		{"evidence", "--unknown"},
	} {
		if code, _, _ := exec(args...); code != exitUsage {
			t.Errorf("%q: 종료 코드 %d", args, code)
		}
	}
}
