package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/triage"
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
	return exec(append([]string{"env-draft", "--week", "2026-W50", "--runs", "runs", "--container", "o/r", "--repository", "o/runs"}, extra...)...)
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
	for _, want := range []string{"TC 3개: `demo-a`, `demo-b`, `demo-c`", "횟수: 3번", "처음: 2026-12-08T00:00:00Z", "마지막: 2026-12-09T00:00:00Z",
		"https://github.com/o/runs/actions/runs/101/attempts/1", "https://github.com/o/runs/actions/runs/102/attempts/1"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q가 없음:\n%s", want, body)
		}
	}
	for _, want := range []string{"::warning::connection_refused에 사람이 채울 것: situation\n",
		"::warning::connection_refused에 사람이 채울 것: evidence\n", "초안 1개, 묶지 못한 실패 0건\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%q가 없음:\n%s", want, stdout)
		}
	}
	if code, _, _ := envDraft(); code != exitStore {
		t.Errorf("앞 초안을 덮음: 종료 코드 %d", code)
	}
}

// 환경으로 확정했지만 증상도 버그도 모르는 실패는 조용히 빠지지 않는다.
func TestEnvDraftUnlinked(t *testing.T) {
	envRuns(t)
	writeFile(t, "runs/b/triage.json", `{"version":1,"run_id":"102-1","failures":[
		{"tc":"demo-c","verdict":"fail","candidate":"unclassified","rules":[]}]}`)
	writeFile(t, "triage/2026-W50.yaml",
		"version: 1\nweek: 2026-W50\nconfirmed:\n  - {run: 102-1, tc: demo-c, cause: environment, note: 확인}\n")
	code, stdout, stderr := envDraft()
	if code != exitOK || !strings.Contains(stdout, "초안 1개, 묶지 못한 실패 1건\n묶지 못함: run 102-1, tc demo-c.") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

// 본문이 상한을 넘으면 입력 오류가 아니라 쓰지 못한 것이다.
func TestEnvDraftBodyTooBig(t *testing.T) {
	envRuns(t)
	code, stdout, stderr := envDraft("--repository", "o/"+strings.Repeat("a", 65536))
	if code != exitStore || len(drafts(t)) != 0 || !strings.Contains(stderr, "body가 65536바이트를 넘음") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

// 판정 불가인 실패 하나만 있어도 초안이 나온다. 규칙이 붙인 후보부터 이어서 본다.
func TestEnvDraftUndecidable(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "runs/a/selection.json", `{"version":1,"run_id":"101-1","mode":"approved","started_at":"2026-12-08T00:00:00Z"}`)
	result := judge.Result{TC: "demo-b", Verdict: judge.Undecidable, Reasons: []judge.Reason{{Code: "log_unreadable"}}}
	classified, err := triage.Classify("101-1", []judge.Result{result}, []report.Test{{TC: "demo-b"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{
		"results.json": judge.Run{RunID: "101-1", Results: []judge.Result{result}}, "triage.json": classified,
	} {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, "runs/a/"+name, string(data))
	}
	code, stdout, stderr := envDraft()
	if got := drafts(t); code != exitOK || len(got) != 1 || got[0] != "log_unreadable" {
		t.Errorf("종료 코드 %d, 초안 %v: %s%s", code, got, stdout, stderr)
	}
}

func TestEnvDraftRegistered(t *testing.T) {
	const bug = "version: 1\nbugs:\n  - {id: shop-start, symptom: connection_refused, note: 준비 전에 요청함%s}\n"
	const issue = `, issue: "https://github.com/o/r/issues/3"`
	for name, c := range map[string]struct {
		fields string
		want   int
	}{
		"no_issue":   {"", 1},
		"open":       {issue, 0},
		"recurred":   {issue + `, fixed_at: "2026-12-08T12:00:00Z"`, 1},
		"not_yet":    {issue + `, fixed_at: "2026-12-10T00:00:00Z"`, 0},
		"fixed_only": {`, fixed_at: "2026-12-10T00:00:00Z"`, 0},
		"fixed_long": {issue + `, fixed_at: "2026-12-01T00:00:00Z"`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			envRuns(t)
			writeFile(t, "triage/bugs/environment.yaml", strings.Replace(bug, "%s", c.fields, 1))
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
}

// 뒤에 준 플래그가 envDraft의 기본값을 덮는다.
func TestEnvDraftUsage(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"week_empty":               {[]string{"--week", ""}, "사용법:"},
		"dir_empty":                {[]string{"--dir", ""}, "사용법:"},
		"situation_without_key":    {[]string{"--situation", "situation.txt"}, "사용법:"},
		"evidence_ref_without_key": {[]string{"--evidence-ref", "a:b"}, "사용법:"},
		"situation_missing":        {[]string{"--key", "connection_refused", "--situation", "none.txt"}, "상황 파일을 읽지 못함:"},
		"week":                     {[]string{"--week", "2026-99"}, "주:"},
		"key_unknown":              {[]string{"--key", "dns"}, "key:"},
		"container":                {[]string{"--container", "bad"}, "container는 소유자/저장소 형식"},
		"repository":               {[]string{"--repository", "bad"}, "repository는 소유자/저장소 형식"},
	} {
		t.Run(name, func(t *testing.T) {
			envRuns(t)
			writeFile(t, "situation.txt", "주문 화면이 열리지 않음")
			code, stdout, stderr := envDraft(c.args...)
			if code != exitUsage || len(drafts(t)) != 0 || !strings.Contains(stderr, c.want) {
				t.Errorf("종료 코드 %d, 초안 %v: %s%s", code, drafts(t), stdout, stderr)
			}
		})
	}
}

func TestEnvDraftExitCodes(t *testing.T) {
	const confirmed = "version: 1\nweek: 2026-W50\nconfirmed:\n  - "
	for name, c := range map[string]struct {
		path, content string
		want          int
	}{
		"sensitive_note":    {"triage/bugs/environment.yaml", "version: 1\nbugs:\n  - {id: a, symptom: connection_refused, note: ghp_0123456789abcdefgh}\n", exitUndecidable},
		"confirmed_invalid": {"triage/2026-W50.yaml", "version: 2\n", exitUsage},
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

func TestEnvDraftNoRuns(t *testing.T) {
	envRuns(t)
	if code, _, _ := exec("env-draft", "--week", "2026-W49", "--runs", "runs", "--container", "o/r", "--repository", "o/runs"); code != exitUndecidable {
		t.Errorf("종료 코드 %d", code)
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
	// 확정 항목이 가리키지 않아도 등록 파일의 오류를 찾는다.
	writeFile(t, "triage/2026-W50.yaml", "version: 1\nweek: 2026-W50\n")
	writeFile(t, "triage/bugs/environment.yaml", "version: 1\nbugs:\n  - {id: shop-start}\n")
	if code, _, _ := exec("triage", "lint"); code != exitFail {
		t.Errorf("틀린 등록 파일: 종료 코드 %d", code)
	}
}
