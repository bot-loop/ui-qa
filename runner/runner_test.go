package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/testcase"
)

// fake는 가짜 Playwright다.
type fake struct {
	all, matched report.Report // grep이 없을 때와 있을 때의 목록
	listErr      error
	passed       bool
	ran          []string // Test에 넘어온 식
}

func (f *fake) List(_ context.Context, grep string) (report.Report, error) {
	if grep == "" {
		return f.all, f.listErr
	}
	return f.matched, nil
}

func (f *fake) Test(_ context.Context, grep string) (bool, error) {
	f.ran = append(f.ran, grep)
	return f.passed, nil
}

func (f *fake) Environment(context.Context) Environment { return Environment{Commit: "abc"} }

func listed(tests ...report.Test) report.Report { return report.Report{Tests: tests} }

func config(t *testing.T, cases ...testcase.Case) Config {
	t.Helper()
	return Config{
		RunID: "r1", RunDir: filepath.Join(t.TempDir(), "out", "r1"), Cases: cases,
		Now: func() time.Time { return time.Date(2026, 12, 23, 9, 0, 0, 0, time.FixedZone("KST", 9*3600)) },
	}
}

func readSelection(t *testing.T, c Config) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(c.RunDir, "selection.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRun(t *testing.T) {
	for _, passed := range []bool{true, false} {
		p := &fake{all: listed(test("aa"), test("zz")), matched: listed(test("aa")), passed: passed}
		c := config(t, approved("aa"))
		got, err := Run(t.Context(), p, c)
		if err != nil || got != passed || len(p.ran) != 1 || p.ran[0] != Grep([]report.Test{test("aa")}) {
			t.Fatalf("Run() = %v, %v, ran %q", got, err, p.ran)
		}
		var raw map[string]any
		if err := json.Unmarshal(readSelection(t, c), &raw); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{
			"version": 1.0, "run_id": "r1", "mode": "approved", "started_at": "2026-12-23T00:00:00Z",
			"environment": map[string]any{"commit": "abc", "dirty": false, "os": "", "node": ""},
			"tcs":         []any{map[string]any{"id": "aa", "case_digest": "aa-digest", "file": "aa.spec.ts", "title": "제목 aa"}},
			"excluded":    []any{map[string]any{"id": "zz", "reason": "no_case"}},
		}
		if !reflect.DeepEqual(raw, want) {
			t.Errorf("selection = %v", raw)
		}
	}
}

func TestRunRefusesExtraMatch(t *testing.T) {
	// 하나만 달라도 고른 테스트와 다른 테스트다.
	title, file, suite, tc := test("aa"), test("aa"), test("aa"), test("aa")
	tc.TC = "bb"
	title.Title = "제목 AA"
	file.File = "AA.spec.ts"
	suite.Suites = []string{"묶음"}
	for name, matched := range map[string]report.Report{
		"extra":       listed(test("aa"), test("bb")),
		"other":       listed(test("bb")),
		"other_tc":    listed(tc),
		"other_title": listed(title),
		"other_file":  listed(file),
		"other_suite": listed(suite),
		"nothing":     listed(),
	} {
		t.Run(name, func(t *testing.T) {
			p := &fake{all: listed(test("aa"), test("bb")), matched: matched, passed: true}
			c := config(t, approved("aa"))
			passed, err := Run(t.Context(), p, c)
			if err == nil || passed || len(p.ran) != 0 || errors.Is(err, ErrInput) || errors.Is(err, ErrStore) {
				t.Errorf("Run() = %v, %v, ran %q", passed, err, p.ran)
			}
			if _, err := os.Stat(c.RunDir); err == nil {
				t.Error("선택을 남김")
			}
		})
	}
}

func TestRunListProblems(t *testing.T) {
	good := listed(test("aa"))
	noTC := listed(test("aa"), test(""))
	duplicate := listed(test("aa"), test("aa"))
	runError := good
	runError.Errors = []string{"SyntaxError"}
	for name, p := range map[string]*fake{
		"list_error":    {all: good, matched: good, listErr: errors.New("boom")},
		"run_error":     {all: runError, matched: good},
		"no_tc":         {all: noTC, matched: good},
		"duplicate_tc":  {all: duplicate, matched: good},
		"matched_error": {all: good, matched: runError},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Run(t.Context(), p, config(t, approved("aa"))); err == nil || len(p.ran) != 0 {
				t.Errorf("err = %v, ran %q", err, p.ran)
			}
		})
	}
}

func TestRunExistingSelection(t *testing.T) {
	p := &fake{all: listed(test("aa")), matched: listed(test("aa")), passed: true}
	c := config(t, approved("aa"))
	if err := os.MkdirAll(c.RunDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.RunDir, "selection.json"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	passed, err := Run(t.Context(), p, c)
	if !errors.Is(err, ErrStore) || passed || len(p.ran) != 0 || string(readSelection(t, c)) != "old" {
		t.Errorf("Run() = %v, %v, ran %q", passed, err, p.ran)
	}
}
