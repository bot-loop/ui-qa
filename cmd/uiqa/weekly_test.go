package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

// 2026-W50이 끝나는 시각이다.
var weekEnd = time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

// weekFolder는 approved 실행 하나와 빈 TC 폴더를 둔 작업 폴더로 옮긴다.
func weekFolder(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeFile(t, "runs/r1/selection.json",
		`{"version":1,"run_id":"r1","mode":"approved","started_at":"2026-12-09T00:00:00Z"}`)
	writeFile(t, "runs/r1/results.json", `{"run_id":"r1","results":[{"tc":"demo-order","verdict":"fail"}]}`)
	writeFile(t, "tc/README.md", "")
}

func weeklyAt(now time.Time, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := weeklyReport(append([]string{"--week", "2026-W50", "--runs", "runs"}, args...), &stdout, &stderr, now)
	return code, stdout.String(), stderr.String()
}

func TestWeeklyCommandUnfinishedWeek(t *testing.T) {
	weekFolder(t)
	if code, stdout, _ := weeklyAt(weekEnd.Add(-time.Second)); code != exitUsage || stdout != "" {
		t.Errorf("끝나기 전: 종료 코드 %d, %q", code, stdout)
	}
	if code, stdout, stderr := weeklyAt(weekEnd); code != exitOK || !strings.Contains(stdout, "주간 보고 2026-W50") {
		t.Errorf("끝난 시각: 종료 코드 %d, %q %q", code, stdout, stderr)
	}
}

func TestWeeklyCommandExistingReport(t *testing.T) {
	weekFolder(t)
	const out = "docs/reports/2026-W50.md"
	if code, stdout, stderr := weeklyAt(weekEnd, "--out", out); code != exitOK || stdout != "" {
		t.Fatalf("종료 코드 %d, %q %q", code, stdout, stderr)
	}
	if data, err := os.ReadFile(out); err != nil || !strings.Contains(string(data), "주간 보고 2026-W50") {
		t.Fatalf("보고 = %q, %v", data, err)
	}
	writeFile(t, out, "앞 보고")
	if code, _, _ := weeklyAt(weekEnd, "--out", out); code != exitStore {
		t.Errorf("종료 코드 %d", code)
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "앞 보고" {
		t.Errorf("앞 보고가 바뀜: %q, %v", data, err)
	}
}

func TestWeeklyCommandConfirmedFile(t *testing.T) {
	const confirmed = "version: 1\nweek: 2026-W50\nconfirmed:\n  - {run: r1, tc: demo-order, cause: product, note: 확인}\n"
	weekFolder(t)
	writeFile(t, "triage/2026-W50.yaml", confirmed)
	writeFile(t, "other/2026-W49.yaml", "version: 1\nweek: 2026-W49\n")
	code, stdout, stderr := weeklyAt(weekEnd)
	if code != exitOK || !strings.Contains(stdout, "| r1 | demo-order | product | <code>확인</code> |") {
		t.Errorf("기본 확정 파일: 종료 코드 %d, %q %q", code, stdout, stderr)
	}
	for _, path := range []string{"none.yaml", "other/2026-W49.yaml"} {
		if code, _, _ := weeklyAt(weekEnd, "--triage", path); code != exitUsage {
			t.Errorf("%s: 종료 코드 %d", path, code)
		}
	}
}

func TestWeeklyCommandEnvBugs(t *testing.T) {
	const bugs = "version: 1\nbugs:\n" +
		"  - {id: shop-start, symptom: connection_refused, fixed_at: \"2026-12-08T00:00:00Z\", note: 준비 전에 요청함}\n" +
		"  - {id: runner-lost, note: 러너가 멈춤}\n" +
		"  - {id: disk-full, fixed_at: \"2026-12-01T00:00:00Z\", note: 저장 공간 부족}\n"
	weekFolder(t)
	writeFile(t, "runs/r1/triage.json", `{"version":1,"run_id":"r1","failures":[
		{"tc":"demo-order","verdict":"fail","candidate":"environment","rules":["connection"],"symptom":"connection_refused"}]}`)
	writeFile(t, "triage/bugs/environment.yaml", bugs)
	writeFile(t, "other/bugs.yaml", bugs)
	for _, args := range [][]string{nil, {"--env-bugs", "other/bugs.yaml"}} {
		code, stdout, stderr := weeklyAt(weekEnd, args...)
		if code != exitOK || !strings.Contains(stdout, "| <code>shop-start</code> | 고친 뒤 다시 남(1번) | 1 (0) |") ||
			!strings.Contains(stdout, "| <code>runner-lost</code> | 고치지 않음 | 0 (0) |") || strings.Contains(stdout, "disk-full") {
			t.Errorf("%v: 종료 코드 %d, %s%s", args, code, stdout, stderr)
		}
	}
	for _, path := range []string{"none.yaml", ""} {
		if code, _, _ := weeklyAt(weekEnd, "--env-bugs", path); code != exitUsage {
			t.Errorf("%q: 종료 코드 %d", path, code)
		}
	}
}

func TestWeeklyCommandExitCodes(t *testing.T) {
	for name, c := range map[string]struct {
		path, content string
		want          int
	}{
		"confirmed_invalid":         {"triage/2026-W50.yaml", "version: 2\n", exitUsage},
		"confirmed_unknown_failure": {"triage/2026-W50.yaml", "version: 1\nweek: 2026-W50\nconfirmed:\n  - {run: r9, tc: demo-order, cause: product, note: 확인}\n", exitUsage},
		"env_bugs_invalid":          {"triage/bugs/environment.yaml", "version: 2\n", exitUsage},
		"tc_invalid":                {"tc/demo-order.yaml", "version: 2\n", exitUsage},
		"guard_broken":              {"runs/r1/assertguard.json", "{", exitUndecidable},
		"results_broken":            {"runs/r2/selection.json", "{", exitUndecidable},
	} {
		t.Run(name, func(t *testing.T) {
			weekFolder(t)
			writeFile(t, c.path, c.content)
			if code, stdout, stderr := weeklyAt(weekEnd); code != c.want || stdout != "" {
				t.Errorf("종료 코드 %d, %q %q", code, stdout, stderr)
			}
		})
	}
	t.Run("no_runs", func(t *testing.T) {
		weekFolder(t)
		writeFile(t, "runs/r1/selection.json",
			`{"version":1,"run_id":"r1","mode":"approved","started_at":"2026-12-01T00:00:00Z"}`)
		if code, _, _ := weeklyAt(weekEnd); code != exitUndecidable {
			t.Errorf("종료 코드 %d", code)
		}
	})
	t.Run("no_tc_folder", func(t *testing.T) {
		weekFolder(t)
		if code, _, _ := weeklyAt(weekEnd, "--tc", "none"); code != exitUsage {
			t.Errorf("종료 코드 %d", code)
		}
	})
}
