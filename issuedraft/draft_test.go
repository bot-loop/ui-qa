package issuedraft

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
)

const (
	evidenceURL = "https://github.com/o/r/actions/runs/1/artifacts/2"
	commit      = "0123456789abcdef0123456789abcdef01234567"
)

func input() Input {
	return Input{
		Selection: runner.Selection{
			RunID: "r1", Mode: runner.ModeApproved,
			TCs: []runner.Selected{{ID: "demo-order", CaseDigest: "d1"}},
		},
		Result: judge.Result{TC: "demo-order", Verdict: judge.Fail, Reasons: []judge.Reason{{Code: "missing"}}},
		Case:   testcase.Case{ID: "demo-order", Title: "주문", Digest: "d1", Source: testcase.Source{Doc: "specs/a.md"}},
		File:   "order.spec.ts", Container: "o/r", EvidenceURL: evidenceURL,
	}
}

func TestBuildRejects(t *testing.T) {
	if _, err := Build(input()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Input){
		"passed":      func(in *Input) { in.Result.Verdict = judge.Pass },
		"needs_check": func(in *Input) { in.Result.Verdict = judge.NeedsCheck },
		"undecidable": func(in *Input) { in.Result.Verdict = judge.Undecidable },
		"seed":        func(in *Input) { in.Selection.Mode = runner.ModeSeed },
		"rerun":       func(in *Input) { in.Selection.Mode = runner.ModeRerun },

		"no_reason":    func(in *Input) { in.Result.Reasons = nil },
		"other_result": func(in *Input) { in.Result.TC = "demo-cart" },
		"not_selected": func(in *Input) { in.Selection.TCs = nil },
		"case_changed": func(in *Input) { in.Case.Digest = "d2" },

		"container":          func(in *Input) { in.Container = "o" },
		"container_too_long": func(in *Input) { in.Container = "o/" + strings.Repeat("r", 199) },
		"evidence_ref_space": func(in *Input) { in.EvidenceRef = "a b" },
		"situation_too_long": func(in *Input) { in.Situation = strings.Repeat("a", 8<<10+1) },
		"situation_binary":   func(in *Input) { in.Situation = "\xff" },

		"evidence_url_empty":      func(in *Input) { in.EvidenceURL = "" },
		"evidence_url_http":       func(in *Input) { in.EvidenceURL = "http" + strings.TrimPrefix(evidenceURL, "https") },
		"evidence_url_query":      func(in *Input) { in.EvidenceURL = evidenceURL + "?sig=abc" },
		"evidence_url_fragment":   func(in *Input) { in.EvidenceURL = evidenceURL + "#a" },
		"evidence_url_userinfo":   func(in *Input) { in.EvidenceURL = "https://u:p@github.com/o/r/actions/runs/1/artifacts/2" },
		"evidence_url_other_host": func(in *Input) { in.EvidenceURL = "https://example.com/o/r/actions/runs/1/artifacts/2" },
		"evidence_url_not_artifact": func(in *Input) {
			in.EvidenceURL = "https://github.com/o/r/actions/runs/1"
		},
		"evidence_url_markup": func(in *Input) { in.EvidenceURL = evidenceURL + ">" },

		"trace_url_query":          func(in *Input) { in.TraceURL = "https://example.com/t.zip?sig=abc" },
		"trace_url_userinfo":       func(in *Input) { in.TraceURL = "https://u@example.com/t.zip" },
		"trace_url_http":           func(in *Input) { in.TraceURL = "http://example.com/t.zip" },
		"trace_url_loopback":       func(in *Input) { in.TraceURL = "https://127.0.0.1/t.zip" },
		"trace_url_short_ip":       func(in *Input) { in.TraceURL = "https://127.1/t.zip" },
		"trace_url_ipv6":           func(in *Input) { in.TraceURL = "https://[::1]/t.zip" },
		"trace_url_localhost":      func(in *Input) { in.TraceURL = "https://localhost/t.zip" },
		"trace_url_localhost_dot":  func(in *Input) { in.TraceURL = "https://localhost./t.zip" },
		"trace_url_sub_localhost":  func(in *Input) { in.TraceURL = "https://a.localhost/t.zip" },
		"trace_url_no_dot":         func(in *Input) { in.TraceURL = "https://intranet/t.zip" },
		"trace_url_parse_failure":  func(in *Input) { in.TraceURL = "https://example.com/%zz" },
		"trace_url_line_separator": func(in *Input) { in.TraceURL = "https://example.com/a\nb" },
	} {
		t.Run(name, func(t *testing.T) {
			in := input()
			change(&in)
			if _, err := Build(in); !errors.Is(err, ErrInput) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestBuildRejectsCommandValues(t *testing.T) {
	for name, value := range map[string]string{
		"semicolon": "x; echo y",
		"after":     commit + "; echo y",
		"before":    "x " + commit,
		"newline":   commit + "\necho y",
		"last_line": commit + "\n",
		"option":    "--force",
		"branch":    "main",
		"short":     commit[:7],
		"41":        commit + "0",
		"not_hex":   "g" + commit[1:],
		"upper":     strings.ToUpper(commit),
		"one_upper": strings.Replace(commit, "f", "F", 1),
		"upper_64":  strings.ToUpper(commit + commit[:24]),
	} {
		t.Run("commit_"+name, func(t *testing.T) {
			in := input()
			in.Selection.Environment.Commit = value
			rejects(t, in, value)
		})
	}
	for name, value := range map[string]string{
		"and":           "a.spec.ts && echo y",
		"semicolon":     "a;echo.spec.ts",
		"pipe":          "a|sh.spec.ts",
		"substitution":  "$(id).spec.ts",
		"backtick":      "`id`.spec.ts",
		"space":         "a b.spec.ts",
		"newline":       "a.spec.ts\necho y",
		"line_before":   "x\na.spec.ts",
		"last_line":     "a.spec.ts\n",
		"empty":         "",
		"parent":        "../a.spec.ts",
		"parent_inside": "a/../../b.spec.ts",
		"absolute":      "/a.spec.ts",
		"option":        "a/--x.spec.ts",
		"no_name":       "a/.spec.ts",
		"not_spec":      "fixtures.ts",
		"any_char":      "a.specxts",
	} {
		t.Run("file_"+name, func(t *testing.T) {
			in := input()
			in.File = value
			rejects(t, in, value)
		})
	}
}

// rejects는 초안이 없고 오류 문구에 value가 없는지 본다.
func rejects(t *testing.T, in Input, value string) {
	t.Helper()
	d, err := Build(in)
	if !errors.Is(err, ErrInput) || d.Content != nil {
		t.Fatalf("err = %v\n%s", err, d.Content)
	}
	if value != "" && strings.Contains(err.Error(), value) {
		t.Errorf("오류에 입력값이 있음: %v", err)
	}
}

func TestBuildCommandValues(t *testing.T) {
	for _, c := range []struct{ commit, file string }{
		{commit, "order.spec.ts"},
		{commit + commit[:24], "shop/v1.2/order_new-2.spec.ts"},
	} {
		in := input()
		in.Selection.Environment.Commit, in.File = c.commit, c.file
		d, err := Build(in)
		if err != nil {
			t.Errorf("%q, %q: %v", c.commit, c.file, err)
			continue
		}
		want := "    git checkout " + c.commit + "\n    cd e2e\n    npm ci --ignore-scripts\n    npx playwright test tests/" + c.file + "\n"
		if !strings.Contains(string(d.Content), want) {
			t.Errorf("%q가 없음:\n%s", want, d.Content)
		}
	}
}

func TestBuildLinks(t *testing.T) {
	in := input()
	in.Files = []string{"trace.zip"}
	for _, c := range []struct{ url, want string }{
		{"https://example.com/a/trace.zip", "<https://trace.playwright.dev/?trace=https%3A%2F%2Fexample.com%2Fa%2Ftrace.zip>"},
		{"", "    npx playwright show-trace demo-order/trace.zip\n"},
	} {
		in.TraceURL = c.url
		d, err := Build(in)
		if err != nil || !strings.Contains(string(d.Content), c.want) {
			t.Errorf("%q: %v\n%s", c.url, err, d.Content)
		}
	}
	in.Files = nil
	if d, err := Build(in); err != nil || !strings.Contains(string(d.Content), "trace: 파일이 없음") {
		t.Errorf("trace 없음: %v\n%s", err, d.Content)
	}
}

func TestBuildScansEverything(t *testing.T) {
	const token = "ghp_0123456789abcdefgh"
	for name, change := range map[string]func(*Input){
		"title":        func(in *Input) { in.Case.Title = token },
		"log":          func(in *Input) { in.Result.LogLines = []string{`{"path":"/home/x"}`} },
		"situation":    func(in *Input) { in.Situation = "a@example.com" },
		"trace_url":    func(in *Input) { in.TraceURL = "https://example.com/" + token },
		"evidence_ref": func(in *Input) { in.EvidenceRef = token },
	} {
		t.Run(name, func(t *testing.T) {
			in := input()
			change(&in)
			if d, err := Build(in); !errors.Is(err, ErrSensitive) || d.Content != nil || strings.Contains(err.Error(), token) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestBuildOmitsDetail(t *testing.T) {
	in := input()
	in.Result.Reasons = []judge.Reason{
		{Code: "mismatch", Detail: "보이는 값"},
		{Code: "log_unreadable", Detail: "open /home/runner/server.jsonl"},
		{Code: "screen_failed", Detail: "숨기는 값"},
	}
	d, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	got := string(d.Content)
	if !strings.Contains(got, "`mismatch` `보이는 값`") || strings.Contains(got, "server.jsonl") || strings.Contains(got, "숨기는 값") {
		t.Errorf("%s", got)
	}
	if d.Params.DedupeKey != "ui-qa:demo-order:mismatch" {
		t.Errorf("dedupe_key = %q", d.Params.DedupeKey)
	}
}

// prose는 알림이 가는 자리, 곧 코드 블록과 인라인 코드 밖의 글이다.
func prose(body string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(strings.ReplaceAll(body, "\r", "\n"), "\n") {
		if strings.HasPrefix(line, "    ") {
			continue
		}
		parts := strings.Split(strings.ReplaceAll(line, "``", ""), "`")
		for i := 0; i < len(parts); i += 2 {
			b.WriteString(parts[i] + "\n")
		}
	}
	return b.String()
}

func TestBuildDoesNotMention(t *testing.T) {
	in := input()
	in.Codeowners = []byte("/e2e/tests/ @someone @org/team\n")
	in.Case.Title = "@title 확인"
	in.Case.Source.Section = "@section\n@next"
	in.Case.Steps = []testcase.Step{{Text: "@step"}}
	in.Situation = "첫 줄 @situation\r@after-cr\n\n@after-blank"
	in.Result.LogLines = []string{`{"path":"/@log"}`}
	in.Result.Reasons = []judge.Reason{{Code: "missing", Detail: "@detail"}}
	d, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	got := string(d.Content)
	if strings.Contains(prose(got), "@") {
		t.Errorf("코드 밖의 @:\n%s", got)
	}
	for _, name := range []string{"@someone", "@org/team"} {
		if strings.Contains(got, name) {
			t.Errorf("담당에 @가 남음: %s", name)
		}
	}
	if !strings.Contains(got, "- `someone`\n- `org/team`\n") {
		t.Errorf("담당이 없음:\n%s", got)
	}
}

func TestBuildSections(t *testing.T) {
	in := input()
	for range 51 {
		in.Result.LogLines = append(in.Result.LogLines, "line")
	}
	in.Selection.Environment = runner.Environment{Commit: commit, Dirty: true}
	d, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	got := string(d.Content)
	for _, want := range []string{
		"(사람이 작성)", "전체 51줄 가운데 앞 50줄", "`" + commit + "` (커밋하지 않은 변경 있음)", "OS: 알 수 없음",
		"    git checkout " + commit + "\n", "    npx playwright test tests/order.spec.ts\n",
		"원인 후보: 분류하지 않음", "## 담당 후보\n\n정하지 못함\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q가 없음:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "    line\n"); n != 50 {
		t.Errorf("로그 %d줄", n)
	}
	if !slices.Equal(d.Missing, []string{"situation", "evidence"}) {
		t.Errorf("missing = %q", d.Missing)
	}

	in.Failure = &triage.Failure{Candidate: triage.Product}
	in.Selection.Environment = runner.Environment{}
	d, err = Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(d.Content); !strings.Contains(got, "다시 실행하지 않음") || strings.Contains(got, "git checkout") {
		t.Errorf("%s", got)
	}
}

func TestBuildLimits(t *testing.T) {
	in := input()
	in.Case.Title = strings.Repeat("가", 200)
	d, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(d.Params.Title)); n != 120 || !strings.HasSuffix(d.Params.Title, "가(demo-order) 실패 조사") {
		t.Errorf("title %d자: %q", n, d.Params.Title)
	}
	in.Result.LogLines = []string{strings.Repeat("a", 65536)}
	if _, err := Build(in); err == nil || errors.Is(err, ErrInput) || errors.Is(err, ErrSensitive) {
		t.Errorf("본문 상한: %v", err)
	}
}

type definition struct {
	ID         string `yaml:"id"`
	Parameters []struct {
		Name     string   `yaml:"name"`
		Required bool     `yaml:"required"`
		MaxBytes int      `yaml:"max_bytes"`
		Values   []string `yaml:"values"`
	} `yaml:"parameters"`
}

func action(t *testing.T) ([]byte, definition) {
	t.Helper()
	data, err := os.ReadFile("testdata/create_issue.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var d definition
	if err := yaml.Load(data, &d); err != nil {
		t.Fatal(err)
	}
	return data, d
}

func TestParamsMatchAction(t *testing.T) {
	_, def := action(t)
	fields := map[string]bool{}
	for f := range reflect.TypeFor[Params]().Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		fields[name] = true
	}
	d, err := Build(input())
	if err != nil {
		t.Fatal(err)
	}
	limits := map[string]int{}
	for _, p := range def.Parameters {
		if p.Required && !fields[p.Name] {
			t.Errorf("필수 파라미터 %s가 없음", p.Name)
		}
		delete(fields, p.Name)
		if p.MaxBytes > 0 {
			limits[p.Name] = p.MaxBytes
		}
		if p.Name == "tracker" && !slices.Contains(p.Values, d.Params.Tracker) {
			t.Errorf("tracker %q", d.Params.Tracker)
		}
	}
	if len(fields) > 0 {
		t.Errorf("정의에 없는 파라미터: %v", fields)
	}
	if !reflect.DeepEqual(limits, maxBytes) {
		t.Errorf("상한 %v, 정의 %v", maxBytes, limits)
	}
	if d.Action != def.ID {
		t.Errorf("action %q", d.Action)
	}
}

func TestActionVersion(t *testing.T) {
	data, _ := action(t)
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:])[:16]; got != ActionVersion {
		t.Errorf("정의의 해시 %s, ActionVersion %s", got, ActionVersion)
	}
}

type fakePublisher struct{ calls int }

func (p *fakePublisher) Propose(context.Context, Draft) (string, error) {
	p.calls++
	return "p1", nil
}

func TestSubmitIncomplete(t *testing.T) {
	p := &fakePublisher{}
	if _, err := Submit(context.Background(), p, Draft{Missing: []string{"evidence"}}); !errors.Is(err, ErrIncomplete) || p.calls != 0 {
		t.Errorf("err = %v, 호출 %d회", err, p.calls)
	}
	if id, err := Submit(context.Background(), p, Draft{Missing: []string{}}); err != nil || id != "p1" || p.calls != 1 {
		t.Errorf("id = %q, err = %v, 호출 %d회", id, err, p.calls)
	}
}
