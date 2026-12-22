package runrecord

import (
	"bufio"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bot-loop/bot-record/record"

	"github.com/bot-loop/ui-qa/judge"
)

const logLine = `{"test_id":"r1.demo-open.0","path":"/secret-path"}`

func passRun() Run {
	return Run{
		RunID: "r1", BotVersion: "abc123", Trigger: "human", Repository: "o/r", ReviewSHA: "def456", PRNumber: 7,
		Assertguard: AssertguardPass, OutputBase: "https://example.invalid/artifacts/1",
		Result: judge.Result{
			TC: "demo-open", Title: "화면 제목 문구", Attempt: 0, ScreenStatus: "passed", Verdict: judge.Pass,
			Reasons: []judge.Reason{}, LogLines: []string{logLine}, ExpectDigest: "0123456789abcdef", DurationMs: 1200,
		},
	}
}

func span(t *testing.T, r Run) record.Span {
	t.Helper()
	s, err := Span(r)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSpanAttributes(t *testing.T) {
	want := record.Span{
		"bot.id": "ui-qa", "bot.version": "abc123", "bot.trigger": "human", "bot.task_key": "ui-qa/demo-open",
		"bot.execution_status": "success", "bot.data_scope": "internal",
		"bot.repository": "o/r", "bot.pr_number": 7, "bot.review_sha": "def456",
		"bot.expected_source": "human", "bot.rule_version": "0123456789abcdef",
		"bot.output_ref": "https://example.invalid/artifacts/1#demo-open", "bot.latency_ms": int64(1200),
		"bot.uiqa.tc_id": "demo-open", "bot.uiqa.attempt": 0, "bot.uiqa.verdict": "pass",
		"bot.uiqa.assertguard": "pass", "bot.uiqa.run_id": "r1",
	}
	if got := span(t, passRun()); !maps.Equal(got, want) {
		t.Errorf("span %v", got)
	}

	r := passRun()
	r.PRNumber, r.OutputBase, r.Result.ExpectDigest = 0, "out/r1", ""
	r.Result.Reasons = []judge.Reason{{Code: "no_expectation", Detail: "a"}, {Code: "no_baseline", Detail: "b"}}
	got := span(t, r)
	for _, k := range []string{record.Repository, record.PRNumber, record.ReviewSHA, record.ExpectedSource, record.RuleVersion} {
		if _, ok := got[k]; ok {
			t.Errorf("%s가 있음", k)
		}
	}
	if got[record.OutputRef] != "out/r1/demo-open" || got["bot.uiqa.reason"] != "no_expectation" {
		t.Errorf("span %v", got)
	}

	r.OutputBase = ""
	if _, ok := span(t, r)[record.OutputRef]; ok {
		t.Error("bot.output_ref가 있음")
	}
}

func TestSpanNoResults(t *testing.T) {
	r := passRun()
	r.Result = judge.Result{}
	got := span(t, r)
	if got["bot.uiqa.run_id"] != "r1" || got[record.TaskKey] != "ui-qa/run" || got[record.ExecutionStatus] != "failure" || got["bot.uiqa.reason"] != "no_results" {
		t.Errorf("span %v", got)
	}
	for _, k := range []string{"bot.uiqa.tc_id", "bot.uiqa.verdict", record.LatencyMs} {
		if _, ok := got[k]; ok {
			t.Errorf("%s가 있음", k)
		}
	}
}

func TestSpanStatus(t *testing.T) {
	for name, c := range map[string]struct {
		verdict      judge.Verdict
		screen, want string
	}{
		"pass":        {judge.Pass, "passed", "success"},
		"fail":        {judge.Fail, "failed", "success"},
		"undecidable": {judge.Undecidable, "passed", "undecidable"},
		"needs_check": {judge.NeedsCheck, "passed", "undecidable"},
		"timeout":     {judge.Fail, "timedOut", "timeout"},
	} {
		t.Run(name, func(t *testing.T) {
			r := passRun()
			r.Result.Verdict, r.Result.ScreenStatus = c.verdict, c.screen
			if got := span(t, r)[record.ExecutionStatus]; got != c.want {
				t.Errorf("상태 %v", got)
			}
		})
	}
}

// 오류에 속성 이름이 있어야 그 검사가 거른 것이다.
func TestSpanInvalid(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Run)
		want   string
	}{
		"no_run_id":        {func(r *Run) { r.RunID = "" }, "bot.uiqa.run_id"},
		"bad_trigger":      {func(r *Run) { r.Trigger = "cron" }, "bot.trigger"},
		"no_bot_version":   {func(r *Run) { r.BotVersion = "" }, "bot.version"},
		"negative_latency": {func(r *Run) { r.Result.DurationMs = -1 }, "bot.latency_ms"},
		"no_verdict":       {func(r *Run) { r.Result.Verdict = "" }, "bot.uiqa.verdict"},
		"no_tc":            {func(r *Run) { r.Result.TC = "" }, "bot.uiqa.tc_id"},
		"bad_attempt":      {func(r *Run) { r.Result.Attempt = -1 }, "bot.uiqa.attempt"},
		"bad_assertguard":  {func(r *Run) { r.Assertguard = "skipped" }, "bot.uiqa.assertguard"},
		"no_assertguard":   {func(r *Run) { r.Assertguard = "" }, "bot.uiqa.assertguard"},
	} {
		t.Run(name, func(t *testing.T) {
			r := passRun()
			c.change(&r)
			s, err := Span(r)
			if s != nil || err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("span %v, 오류 %v", s, err)
			}
		})
	}
}

func TestSpanOmitsLogLines(t *testing.T) {
	r := passRun()
	r.Result.Verdict = judge.Fail
	r.Result.Reasons = []judge.Reason{{Code: "missing", Detail: "로그에서 온 문구"}}
	data, err := json.Marshal(span(t, r))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"secret-path", "test_id", "화면 제목 문구", "로그에서 온 문구"} {
		if strings.Contains(string(data), raw) {
			t.Errorf("span에 원문 %q가 있음: %s", raw, data)
		}
	}
}

func TestSpanValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out", "spans.jsonl")
	// 두 번째 Append가 앞의 줄을 덮지 않는다.
	for range 2 {
		if err := Append(path, []record.Span{span(t, passRun())}); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	lines := 0
	for scan := bufio.NewScanner(f); scan.Scan(); lines++ {
		dec := json.NewDecoder(strings.NewReader(scan.Text()))
		dec.UseNumber()
		var s record.Span
		if err := dec.Decode(&s); err != nil {
			t.Fatal(err)
		}
		for k, v := range s {
			if n, ok := v.(json.Number); ok {
				i, err := n.Int64()
				if err != nil {
					t.Fatal(err)
				}
				s[k] = i
			}
		}
		if err := s.Validate(nil); err != nil {
			t.Error(err)
		}
	}
	if lines != 2 {
		t.Errorf("%d줄", lines)
	}
}

// 단언 검사를 하지 못한 실행은 화면 판정과 관계없이 봇 실행의 실패다.
func TestSpanAssertguardError(t *testing.T) {
	r := Run{
		RunID: "r1", BotVersion: "abc", Trigger: "human", Assertguard: AssertguardError,
		Result: judge.Result{TC: "demo-open", Verdict: judge.Pass, ScreenStatus: "passed"},
	}
	s, err := Span(r)
	if err != nil {
		t.Fatal(err)
	}
	if s[record.ExecutionStatus] != "failure" || s[attrAssertguard] != "error" || s[attrVerdict] != "pass" {
		t.Errorf("span %v", s)
	}
}
