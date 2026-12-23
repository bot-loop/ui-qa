package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
)

const (
	resultsPath = "out/r1/results.json"
	openLine    = `{"time":"2026-01-02T03:04:05Z","test_id":"r1.demo-open.0","method":"GET","path":"/","status":200,"event":"page.viewed"}` + "\n"
	openExpect  = "version: 1\ntc: demo-open\nordered: true\nevents:\n  - {method: GET, path: /, status: 200, event: page.viewed}\n"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

type spec struct{ tc, status string }

// judgeRun은 테스트 목록으로 만든 보고서와 서버 로그가 있는 빈 폴더로 옮긴다.
func judgeRun(t *testing.T, log string, specs ...spec) {
	t.Helper()
	list := []any{}
	for _, s := range specs {
		list = append(list, map[string]any{"title": "제목\n::error::x", "file": "a.spec.ts", "tests": []any{map[string]any{
			"expectedStatus": "passed",
			"annotations":    []any{map[string]any{"type": "tc", "description": s.tc}},
			"results":        []any{map[string]any{"status": s.status}},
		}}})
	}
	data, err := json.Marshal(map[string]any{
		"config": map[string]any{"version": "1.66.1"},
		"suites": []any{map[string]any{"specs": list}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	writeFile(t, "out/r1/_raw/report.json", string(data))
	writeFile(t, "out/r1/_raw/server.jsonl", log)
}

func readResults(t *testing.T) judge.Run {
	t.Helper()
	data, err := os.ReadFile(resultsPath)
	if err != nil {
		t.Fatal(err)
	}
	var run judge.Run
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatal(err)
	}
	return run
}

func noResults(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(resultsPath); !os.IsNotExist(err) {
		t.Errorf("판정하지 않아야 하는데 결과가 있음: %v", err)
	}
}

func TestJudgeCommandNeedsCheck(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	code, stdout, stderr := exec("judge", "--run", "r1", "--summary", "summary.md")
	if code != exitOK {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	for _, want := range []string{
		"needs_check demo-open no_expectation\n",
		"::warning::demo-open 확인 필요: no_expectation\n",
		"통과 0, 실패 0, 판정 불가 0, 확인 필요 1\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout에 %q가 없음: %s", want, stdout)
		}
	}
	summary, err := os.ReadFile("summary.md")
	if err != nil || !strings.Contains(string(summary), "| demo-open | needs_check | no_expectation |") {
		t.Errorf("요약 %q, %v", summary, err)
	}
	run := readResults(t)
	if run.RunID != "r1" || len(run.Results) != 1 || run.Results[0].Verdict != judge.NeedsCheck {
		t.Errorf("results.json = %+v", run)
	}
	left, err := filepath.Glob("out/r1/.new-*")
	if err != nil || len(left) != 0 {
		t.Errorf("임시 파일이 남음: %v %v", left, err)
	}
}

func TestJudgeCommandExitCodes(t *testing.T) {
	failLine := strings.Replace(openLine, "200", "500", 1)
	cases := map[string]struct {
		log   string
		specs []spec
		want  int
	}{
		"pass":                   {openLine, []spec{{"demo-open", "passed"}}, exitOK},
		"fail":                   {failLine, []spec{{"demo-open", "passed"}}, exitFail},
		"log_unreadable":         {"broken\n", []spec{{"demo-open", "passed"}}, exitUndecidable},
		"log_empty":              {"", []spec{{"demo-open", "passed"}}, exitUndecidable},
		"fail_beats_undecidable": {openLine, []spec{{"demo-open", "failed"}, {"demo-other", "passed"}}, exitFail},
		"no_tests":               {openLine, nil, exitUndecidable},
	}
	other := strings.Replace(openExpect, "demo-open", "demo-other", 1)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			judgeRun(t, c.log, c.specs...)
			writeFile(t, "e2e/expect/demo-open.yaml", openExpect)
			writeFile(t, "e2e/expect/demo-other.yaml", other)
			if code, _, stderr := exec("judge", "--run", "r1"); code != c.want {
				t.Errorf("종료 코드 %d, want %d: %s", code, c.want, stderr)
			}
		})
	}
}

func TestJudgeCommandNoLogFile(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	if err := os.Remove("out/r1/_raw/server.jsonl"); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := exec("judge", "--run", "r1")
	if code != exitUndecidable || readResults(t).Results[0].Reasons[0].Code != "log_unreadable" {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

func TestJudgeCommandExpectDir(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, "other/demo-open.yaml", openExpect)
	if code, stdout, stderr := exec("judge", "--run", "r1", "--expect", "other"); code != exitOK ||
		!strings.Contains(stdout, "pass demo-open") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

func TestJudgeCommandBadInput(t *testing.T) {
	cases := map[string]map[string]string{
		"expectation": {"e2e/expect/demo-open.yaml": openExpect + "extra: 1\n"},
		"baseline": {
			"e2e/expect/demo-open.yaml":             openExpect + "screens:\n  - {name: home, max_diff_ratio: 0}\n",
			"e2e/expect/screens/demo-open/home.png": "not png",
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"})
			for path, text := range files {
				writeFile(t, path, text)
			}
			if code, _, stderr := exec("judge", "--run", "r1"); code != exitUsage {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			noResults(t)
		})
	}
}

// 결과를 정할 수 없는 보고서는 판정하지 않는다.
func TestJudgeCommandRefusesReport(t *testing.T) {
	cases := map[string][]spec{
		"no_tc":        {{"", "passed"}},
		"duplicate_tc": {{"demo-open", "passed"}, {"demo-open", "passed"}},
		"path_tc":      {{"../demo-open", "passed"}},
	}
	for name, specs := range cases {
		t.Run(name, func(t *testing.T) {
			judgeRun(t, openLine, specs...)
			if code, _, stderr := exec("judge", "--run", "r1"); code != exitUndecidable {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			noResults(t)
		})
	}
	for _, fixture := range []string{"retried", "forbid_only"} {
		t.Run(fixture, func(t *testing.T) {
			chdir(t, fixture)
			if code, _, stderr := exec("judge", "--run", "r1"); code != exitUndecidable {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			noResults(t)
		})
	}
	t.Run("no_report", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if code, _, stderr := exec("judge", "--run", "r1"); code != exitUndecidable {
			t.Errorf("종료 코드 %d: %s", code, stderr)
		}
	})
}

func TestJudgeCommandSkipped(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "skipped"})
	if code, stdout, stderr := exec("judge", "--run", "r1"); code != exitFail || !strings.Contains(stdout, "fail demo-open skipped") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

func TestJudgeCommandKeepsResults(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, resultsPath, "old")
	if code, _, stderr := exec("judge", "--run", "r1"); code != exitStore {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
	if data, err := os.ReadFile(resultsPath); err != nil || string(data) != "old" {
		t.Errorf("앞의 결과를 덮음: %q %v", data, err)
	}
}

func TestJudgeCommandSummaryFailure(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	if code, _, stderr := exec("judge", "--run", "r1", "--summary", "none/summary.md"); code != exitStore {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

func TestJudgeCommandUsage(t *testing.T) {
	for _, args := range [][]string{
		{"judge"},
		{"judge", "--run", "../r1"},
		{"judge", "--run", "r1", "extra"},
		{"judge", "--run", "r1", "--expect", ""},
		{"judge", "--unknown"},
	} {
		if code, _, _ := exec(args...); code != exitUsage {
			t.Errorf("%q: 종료 코드 %d", args, code)
		}
	}
}

func TestJudgeCommandExpectPath(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		args  []string
	}{
		"missing_dir":     {nil, []string{"--expect", "e2e/expcet"}},
		"missing_default": {nil, []string{"--expect", "e2e/expect"}},
		"not_dir":         {map[string]string{"file": "x"}, []string{"--expect", "file"}},
		"default_not_dir": {map[string]string{"e2e/expect": "x"}, nil},
		"yml":             {map[string]string{"e2e/expect/demo-open.yml": openExpect}, nil},
		"yml_other_tc":    {map[string]string{"e2e/expect/demo-order.yml": openExpect}, nil},
		"upper_ext":       {map[string]string{"e2e/expect/demo-order.YAML": openExpect}, nil},
		"upper_yml":       {map[string]string{"e2e/expect/demo-order.YML": openExpect}, nil},
		"bad_name":        {map[string]string{"e2e/expect/Demo_Order.yaml": openExpect}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"})
			for path, text := range c.files {
				writeFile(t, path, text)
			}
			code, stdout, stderr := exec(append([]string{"judge", "--run", "r1"}, c.args...)...)
			if code != exitUsage || !strings.Contains(stderr, "기대값을 읽지 못함") {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
			noResults(t)
		})
	}
}

func TestJudgeCommandNotInReport(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, "e2e/expect/demo-open.yaml", openExpect)
	writeFile(t, "e2e/expect/demo-order.yaml", openExpect)
	writeFile(t, "e2e/expect/demo-cart.yaml", openExpect)
	// 파일 이름 순서(demo-cart-gift.yaml이 앞)와 id 순서가 다른 사례다.
	writeFile(t, "e2e/expect/demo-cart-gift.yaml", openExpect)
	// 파일 확장자가 아니거나 하위 폴더에 있으면 기대값이 아니다.
	writeFile(t, "e2e/expect/README.md", "x")
	writeFile(t, "e2e/expect/screens/demo-open/home.png", "x")
	writeFile(t, "e2e/expect/old.yaml/demo-old.yaml", "x")

	code, stdout, stderr := exec("judge", "--run", "r1", "--summary", "summary.md")
	if code != exitOK {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	want := "pass demo-open\n" +
		"not_in_report demo-cart\n::warning::demo-cart 기대값은 있는데 보고서에 없음\n" +
		"not_in_report demo-cart-gift\n::warning::demo-cart-gift 기대값은 있는데 보고서에 없음\n" +
		"not_in_report demo-order\n::warning::demo-order 기대값은 있는데 보고서에 없음\n" +
		"통과 1, 실패 0, 판정 불가 0, 확인 필요 0\n"
	if stdout != want {
		t.Errorf("stdout %q", stdout)
	}
	summary, err := os.ReadFile("summary.md")
	if err != nil || !strings.Contains(string(summary), "- 기대값은 있는데 보고서에 없는 TC: demo-cart, demo-cart-gift, demo-order\n") {
		t.Errorf("요약 %q, %v", summary, err)
	}
	run := readResults(t)
	if len(run.Results) != 1 || !slices.Equal(run.NotInReport, []string{"demo-cart", "demo-cart-gift", "demo-order"}) {
		t.Errorf("results.json = %+v", run)
	}
}

func TestBlockingProblems(t *testing.T) {
	var in []report.Problem
	for _, code := range []string{"no_tc", "duplicate_tc", "skipped", "retried", "run_error"} {
		in = append(in, report.Problem{Code: code})
	}
	var got []string
	for _, p := range blockingProblems(in) {
		got = append(got, p.Code)
	}
	if want := []string{"no_tc", "duplicate_tc", "retried", "run_error"}; !slices.Equal(got, want) {
		t.Errorf("막는 문제 %v, 기대 %v", got, want)
	}
}
