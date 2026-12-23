package main

import (
	"os"
	"strings"
	"testing"
)

const envDir = "out/_env/2026-W50/"

// envRuns는 같은 원인으로 TC 3개가 실패한 실행 둘을 둔다. demo-b는 판정 불가, demo-c는 다시 실행해 통과했다.
func envRuns(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeFile(t, "runs/a/selection.json", `{"version":1,"run_id":"101-1","mode":"approved","started_at":"2026-12-08T00:00:00Z"}`)
	writeFile(t, "runs/a/results.json",
		`{"run_id":"101-1","results":[{"tc":"demo-a","verdict":"fail"},{"tc":"demo-b","verdict":"undecidable"}]}`)
	writeFile(t, "runs/a/triage.json", `{"version":1,"run_id":"101-1","failures":[
		{"tc":"demo-a","verdict":"fail","candidate":"environment","rules":["connection"],"symptom":"connection_refused"},
		{"tc":"demo-b","verdict":"undecidable","candidate":"environment","rules":["connection"],"symptom":"connection_refused"}]}`)
	writeFile(t, "runs/b/selection.json", `{"version":1,"run_id":"102-1","mode":"approved","started_at":"2026-12-09T00:00:00Z"}`)
	writeFile(t, "runs/b/results.json", `{"run_id":"102-1","results":[{"tc":"demo-c","verdict":"fail"}]}`)
	writeFile(t, "runs/b/triage.json", `{"version":1,"run_id":"102-1","failures":[
		{"tc":"demo-c","verdict":"fail","candidate":"flaky","rules":["not_reproduced","connection"],"symptom":"connection_refused"}]}`)
}

func envDraft(extra ...string) (int, string, string) {
	return exec(append([]string{"env-draft", "--week", "2026-W50", "--runs", "runs", "--container", "o/r"}, extra...)...)
}

func drafts(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(envDir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestEnvDraftOnePerCause(t *testing.T) {
	envRuns(t)
	code, stdout, stderr := envDraft()
	if got := drafts(t); code != exitOK || len(got) != 1 || got[0] != "connection_refused" {
		t.Fatalf("종료 코드 %d, 초안 %v: %s%s", code, got, stdout, stderr)
	}
	body := readFile(t, envDir+"connection_refused/body.md")
	for _, want := range []string{"TC 3개: `demo-a`, `demo-b`, `demo-c`", "횟수: 3번", "2026-12-08T00:00:00Z", "2026-12-09T00:00:00Z"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q가 없음:\n%s", want, body)
		}
	}
	if code, _, _ := envDraft(); code != exitStore {
		t.Errorf("앞 초안을 덮음: 종료 코드 %d", code)
	}
}

func TestEnvDraftRegistered(t *testing.T) {
	const bug = "version: 1\nbugs:\n  - {id: shop-start, symptom: connection_refused, note: 준비 전에 요청함, issue: \"https://github.com/o/r/issues/3\"%s}\n"
	for name, c := range map[string]struct {
		fixed string
		want  int
	}{
		"open":       {"", 0},
		"recurred":   {`, fixed_at: "2026-12-08T12:00:00Z"`, 1},
		"not_yet":    {`, fixed_at: "2026-12-10T00:00:00Z"`, 0},
		"fixed_long": {`, fixed_at: "2026-12-01T00:00:00Z"`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			envRuns(t)
			writeFile(t, "triage/bugs/environment.yaml", strings.Replace(bug, "%s", c.fixed, 1))
			if code, stdout, stderr := envDraft(); code != exitOK || len(drafts(t)) != c.want {
				t.Errorf("종료 코드 %d, 초안 %v: %s%s", code, drafts(t), stdout, stderr)
			}
		})
	}
}

func TestEnvDraftKey(t *testing.T) {
	envRuns(t)
	writeFile(t, "situation.txt", "주문 화면이 열리지 않음")
	code, stdout, stderr := envDraft("--key", "connection_refused", "--situation", "situation.txt", "--evidence-ref", "a:b")
	if code != exitOK || strings.Contains(stdout, "::warning::") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	if code, _, _ := envDraft("--key", "dns"); code != exitUsage {
		t.Errorf("없는 묶음: 종료 코드 %d", code)
	}
	if code, _, _ := envDraft("--situation", "situation.txt"); code != exitUsage {
		t.Errorf("묶음 없이 상황: 종료 코드 %d", code)
	}
}

func TestEnvDraftExitCodes(t *testing.T) {
	const confirmed = "version: 1\nweek: 2026-W50\nconfirmed:\n  - "
	for name, c := range map[string]struct {
		path, content string
		want          int
	}{
		"bugs_invalid":      {"triage/bugs/environment.yaml", "version: 2\n", exitUsage},
		"unknown_bug":       {"triage/2026-W50.yaml", confirmed + "{run: 101-1, tc: demo-a, cause: environment, note: 확인, bug: none}\n", exitUsage},
		"unknown_failure":   {"triage/2026-W50.yaml", confirmed + "{run: 999-1, tc: demo-a, cause: environment, note: 확인}\n", exitUsage},
		"unknown_symptom":   {"runs/a/triage.json", `{"version":1,"run_id":"101-1","failures":[{"tc":"demo-a","candidate":"environment","symptom":"x"}]}`, exitUndecidable},
		"selection_invalid": {"runs/a/selection.json", "{", exitUndecidable},
	} {
		t.Run(name, func(t *testing.T) {
			envRuns(t)
			writeFile(t, c.path, c.content)
			if code, stdout, stderr := envDraft(); code != c.want || len(drafts(t)) != 0 {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
		})
	}
}

func TestTriageLintEnvBugs(t *testing.T) {
	const confirmed = "version: 1\nweek: 2026-W50\nconfirmed:\n  - {run: 1-1, tc: demo-a, cause: environment, note: 확인, bug: shop-start}\n"
	t.Chdir(t.TempDir())
	writeFile(t, "triage/2026-W50.yaml", confirmed)
	if code, _, _ := exec("triage", "lint"); code != exitFail {
		t.Errorf("등록하지 않은 버그: 종료 코드 %d", code)
	}
	writeFile(t, "triage/bugs/environment.yaml", "version: 1\nbugs:\n  - {id: shop-start, note: 준비 전에 요청함}\n")
	if code, _, stderr := exec("triage", "lint"); code != exitOK {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
	writeFile(t, "triage/bugs/environment.yaml", "version: 1\nbugs:\n  - {id: shop-start}\n")
	if code, _, _ := exec("triage", "lint"); code != exitFail {
		t.Errorf("틀린 등록 파일: 종료 코드 %d", code)
	}
}
