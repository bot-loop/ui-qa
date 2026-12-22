package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/triage"
)

// classifyRun은 demo-order가 연결 거부로 실패한 실행 r1을 만든다.
func classifyRun(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeFile(t, "out/r1/_raw/report.json", listJSON(strings.Replace(orderSpec, `"results":[]`,
		`"results":[{"status":"failed","errors":[{"message":"Error: page.goto: net::ERR_CONNECTION_REFUSED at x\nsecret"}]}]`, 1)))
	writeResultsFile(t, result("demo-order", "fail"))
}

func readTriage(t *testing.T) (triage.Classified, string) {
	t.Helper()
	data, err := os.ReadFile("out/r1/triage.json")
	if err != nil {
		t.Fatal(err)
	}
	var c triage.Classified
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	return c, string(data)
}

func TestTriageClassifyCommand(t *testing.T) {
	const rerun = `{"run_id":"r1-r1","results":[{"tc":"demo-order","verdict":"pass"}]}`
	for name, c := range map[string]struct {
		rerun   string
		cause   triage.Cause
		warning bool
	}{
		"no_rerun":     {"", triage.Environment, false},
		"rerun_passed": {rerun, triage.Flaky, false},
		"rerun_broken": {"{", triage.Environment, true},
	} {
		t.Run(name, func(t *testing.T) {
			classifyRun(t)
			if c.rerun != "" {
				writeFile(t, "out/r1-r1/results.json", c.rerun)
			}
			code, stdout, stderr := exec("triage", "classify", "--run", "r1")
			if code != exitOK || strings.Contains(stdout, "::warning::") != c.warning {
				t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
			got, raw := readTriage(t)
			if got.RunID != "r1" || len(got.Failures) != 1 || got.Failures[0].Candidate != c.cause {
				t.Errorf("triage.json = %+v", got)
			}
			// 오류 문구는 남기지 않는다.
			if strings.Contains(raw, "ERR_CONNECTION") || strings.Contains(raw, "secret") {
				t.Errorf("오류 문구가 있음: %s", raw)
			}
			if code, _, _ := exec("triage", "classify", "--run", "r1"); code != exitStore {
				t.Errorf("다시 쓴 종료 코드 %d", code)
			}
		})
	}
	for name, path := range map[string]string{"no_results": resultsPath, "no_report": "out/r1/_raw/report.json"} {
		t.Run(name, func(t *testing.T) {
			classifyRun(t)
			removeFile(t, path)
			if code, _, _ := exec("triage", "classify", "--run", "r1"); code != exitUndecidable {
				t.Errorf("종료 코드 %d", code)
			}
		})
	}
}

const confirmedYAML = "version: 1\nweek: 2026-W52\nconfirmed:\n  - {run: a1, tc: demo-a, cause: product, note: 메모}\n"

func TestTriageLintCommand(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  int
	}{
		"empty":  {map[string]string{"triage/week.go": "package triage"}, exitOK},
		"ok":     {map[string]string{"triage/2026-W52.yaml": confirmedYAML}, exitOK},
		"error":  {map[string]string{"triage/2026-W51.yaml": confirmedYAML, "triage/2026-W52.yaml": confirmedYAML}, exitFail},
		"no_dir": {map[string]string{"x": ""}, exitUndecidable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for path, content := range c.files {
				writeFile(t, path, content)
			}
			if code, stdout, stderr := exec("triage", "lint"); code != c.want {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
		})
	}
}

func TestTriageReportCommand(t *testing.T) {
	setup := func(t *testing.T) {
		t.Helper()
		t.Chdir(t.TempDir())
		writeFile(t, "runs/a1/selection.json", `{"version":1,"run_id":"a1","mode":"approved","started_at":"2026-12-23T00:00:00Z"}`)
		writeFile(t, "runs/a1/results.json", `{"run_id":"a1","results":[{"tc":"demo-a","verdict":"fail"},{"tc":"demo-b","verdict":"fail"}]}`)
		writeFile(t, "runs/spans/spans.jsonl", "")
	}
	report := []string{"triage", "report", "--week", "2026-W52", "--runs", "runs"}
	t.Run("confirmed", func(t *testing.T) {
		setup(t)
		writeFile(t, "triage/2026-W52.yaml", confirmedYAML)
		code, stdout, stderr := exec(report...)
		want := `## 실패 원인 2026-W52

- 실행 1개(세지 않는 seed 실행 0개), selection.json이 없는 폴더 1개
- 실패 2건

| 원인 | 확정 | 미확정 후보 |
|---|---|---|
| product | 1 | 0 |
| automation | 0 | 0 |
| environment | 0 | 0 |
| flaky | 0 | 0 |
| unclassified | - | 1 |

### 확정할 실패

| run | tc | 후보 |
|---|---|---|
| a1 | demo-b | unclassified |
`
		if code != exitOK || !reflect.DeepEqual(stdout, want) {
			t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
		}
	})
	t.Run("no_file", func(t *testing.T) {
		setup(t)
		code, stdout, stderr := exec(report...)
		if code != exitOK || !strings.Contains(stdout, "| unclassified | - | 2 |") {
			t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
		}
	})
	for name, c := range map[string]struct {
		change func(t *testing.T)
		want   int
	}{
		"bad_file": {func(t *testing.T) { writeFile(t, "triage/2026-W52.yaml", "x: 1\n") }, exitUsage},
		"unknown_failure": {func(t *testing.T) {
			writeFile(t, "triage/2026-W52.yaml", strings.Replace(confirmedYAML, "run: a1", "run: a2", 1))
		}, exitUsage},
		"no_runs": {func(t *testing.T) { removeFile(t, "runs/a1/selection.json") }, exitUndecidable},
		"broken":  {func(t *testing.T) { writeFile(t, "runs/a1/results.json", "{") }, exitUndecidable},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			c.change(t)
			if code, stdout, stderr := exec(report...); code != c.want || stdout != "" {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
		})
	}
}
