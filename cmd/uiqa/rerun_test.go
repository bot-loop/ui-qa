package main

import (
	"os"
	"strings"
	"testing"
)

// failedRun은 demo-order가 실패한 실행 r1과, 다시 돌리면 $SELECTED를 보고하는 가짜 Playwright를 만든다.
func failedRun(t *testing.T, verdict, reason string) {
	t.Helper()
	passed := strings.Replace(orderSpec, `"results":[]`, `"results":[{"status":"passed"}]`, 1)
	t.Chdir(t.TempDir())
	fakePlaywright(t, listJSON(passed))
	writeFile(t, "e2e/expect/demo-order.yaml", expectYAML)
	writeFile(t, "out/r1/_raw/report.json", listJSON(passed))
	writeFile(t, "out/r1/selection.json", `{"version":1,"run_id":"r1","mode":"approved","started_at":"2026-12-23T00:00:00Z",`+
		`"tcs":[{"id":"demo-order","case_digest":"d","file":"order.spec.ts","title":"주문"}]}`)
	writeFile(t, "out/r1/results.json", `{"run_id":"r1","results":[{"tc":"demo-order","verdict":"`+verdict+
		`","reasons":[{"code":"`+reason+`"}]}]}`)
}

func TestRerunCommand(t *testing.T) {
	// 가짜 실행은 서버 로그를 남기지 않아 다시 실행의 판정은 undecidable이다. 결과가 저장됐으므로 0이다.
	for name, env := range map[string]string{"passed": "0", "test_failed": "1"} {
		t.Run(name, func(t *testing.T) {
			failedRun(t, "fail", "missing")
			t.Setenv("TEST_EXIT", env)
			before, err := os.ReadFile(resultsPath)
			if err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := exec("rerun", "--run", "r1")
			if code != exitOK || !strings.Contains(stdout, "demo-order") {
				t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
			if after, err := os.ReadFile(resultsPath); err != nil || string(after) != string(before) {
				t.Errorf("원래 결과가 바뀜: %v", err)
			}
			if results, err := loadResults("r1-r1"); err != nil || len(results) != 1 {
				t.Errorf("다시 실행 결과 %v, %v", results, err)
			}
		})
	}
}

func TestRerunCommandNothingToRun(t *testing.T) {
	for name, c := range map[string][2]string{
		"pass":        {"pass", ""},
		"needs_check": {"needs_check", "no_expectation"},
		"skipped":     {"fail", "skipped"},
	} {
		t.Run(name, func(t *testing.T) {
			failedRun(t, c[0], c[1])
			code, stdout, stderr := exec("rerun", "--run", "r1")
			if code != exitOK || !strings.Contains(stdout, "다시 실행할 TC가 없음") {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
			if _, err := os.Stat("out/r1-r1"); !os.IsNotExist(err) {
				t.Errorf("폴더를 만듦: %v", err)
			}
		})
	}
}

func TestRerunCommandErrors(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T)
		want   int
	}{
		"no_results": {func(t *testing.T) { removeFile(t, resultsPath) }, exitUndecidable},
		"no_report":  {func(t *testing.T) { removeFile(t, "out/r1/_raw/report.json") }, exitUndecidable},
		"not_in_report": {func(t *testing.T) {
			writeFile(t, "out/r1/_raw/report.json", listJSON(seedSpec))
		}, exitUndecidable},
		"no_selection":    {func(t *testing.T) { removeFile(t, "out/r1/selection.json") }, exitUndecidable},
		"rerun_no_report": {func(t *testing.T) { t.Setenv("NO_REPORT", "1") }, exitUndecidable},
		"existing":        {func(t *testing.T) { writeFile(t, "out/r1-r1/selection.json", "{}") }, exitStore},
		"bad_expect":      {func(t *testing.T) { writeFile(t, "e2e/expect/demo-order.yaml", "x: 1\n") }, exitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			failedRun(t, "fail", "missing")
			c.change(t)
			if code, stdout, stderr := exec("rerun", "--run", "r1"); code != c.want {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
		})
	}
}

func removeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// 다시 실행은 실패한 TC만 돌리므로 다른 TC의 기대값을 보고서에 없다고 표시하지 않는다.
func TestRerunCommandPartialReport(t *testing.T) {
	failedRun(t, "fail", "missing")
	writeFile(t, "e2e/expect/demo-open.yaml", openExpect)
	code, stdout, stderr := exec("rerun", "--run", "r1")
	if code != exitOK || strings.Contains(stdout, "not_in_report") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

// 다시 돌릴 TC가 없어도 --expect의 오타는 오류이고, 적지 않은 기본 폴더는 없어도 된다.
func TestRerunCommandExpectPath(t *testing.T) {
	failedRun(t, "pass", "")
	if code, stdout, stderr := exec("rerun", "--run", "r1", "--expect", "e2e/expcet"); code != exitUsage {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	failedRun(t, "fail", "missing")
	if err := os.RemoveAll("e2e/expect"); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := exec("rerun", "--run", "r1"); code != exitOK {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

// 다시 실행하는 TC의 기대값 폴더 오류는 실행하기 전에 낸다.
func TestRerunCommandBadExpectName(t *testing.T) {
	failedRun(t, "fail", "missing")
	writeFile(t, "e2e/expect/demo-open.yml", openExpect)
	if code, stdout, stderr := exec("rerun", "--run", "r1"); code != exitUsage {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	if _, err := os.Stat("out/r1-r1"); !os.IsNotExist(err) {
		t.Errorf("실행함: %v", err)
	}
}
