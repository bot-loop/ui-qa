package weekly

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
)

var week = triage.Week{Year: 2026, Number: 50}

// run은 검사 결과 파일이 없는 실행 하나다.
func run(t *testing.T, id string, mode runner.Mode, verdicts ...judge.Verdict) triage.WeekRun {
	t.Helper()
	r := triage.WeekRun{Dir: t.TempDir(), Selection: runner.Selection{RunID: id, Mode: mode}}
	for _, v := range verdicts {
		r.HasResults = true
		r.Results = append(r.Results, judge.Result{TC: "demo-a", Verdict: v})
	}
	return r
}

func guardFile(t *testing.T, r triage.WeekRun, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.Dir, "assertguard.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func build(t *testing.T, c triage.Confirmed, runs ...triage.WeekRun) Summary {
	t.Helper()
	c.Week = week
	s, err := Build(runs, 0, c, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBuild(t *testing.T) {
	t.Run("flaky_pending", func(t *testing.T) {
		r := run(t, "r1", runner.ModeApproved, judge.Fail)
		r.Failures = []triage.Failure{{TC: "demo-a", Candidate: triage.Flaky}}
		s := build(t, triage.Confirmed{}, r)
		if s.FlakyTCs != 0 || s.Causes.Pending[triage.Flaky] != 1 || len(s.Pending) != 1 {
			t.Errorf("flaky %d, 분포 %+v", s.FlakyTCs, s.Causes)
		}
		s = build(t, triage.Confirmed{Entries: []triage.Entry{{Run: "r1", TC: "demo-a", Cause: triage.Flaky}}}, r)
		if s.FlakyTCs != 1 || s.Causes.Pending[triage.Flaky] != 0 || len(s.Entries) != 1 {
			t.Errorf("확정 뒤 flaky %d, 분포 %+v", s.FlakyTCs, s.Causes)
		}
	})
	t.Run("other_cause_not_flaky", func(t *testing.T) {
		r := run(t, "r1", runner.ModeApproved, judge.Fail)
		r.Failures = []triage.Failure{{TC: "demo-a", Candidate: triage.Flaky}}
		s := build(t, triage.Confirmed{Entries: []triage.Entry{{Run: "r1", TC: "demo-a", Cause: triage.Product}}}, r)
		if s.FlakyTCs != 0 {
			t.Errorf("flaky %d", s.FlakyTCs)
		}
	})
	t.Run("flaky_without_results", func(t *testing.T) {
		r := run(t, "r1", runner.ModeApproved)
		r.Failures = []triage.Failure{{TC: triage.RunTC, Candidate: triage.Unclassified}}
		s := build(t, triage.Confirmed{Entries: []triage.Entry{{Run: "r1", TC: triage.RunTC, Cause: triage.Flaky}}}, r)
		if s.FlakyTCs != 0 || s.Causes.Confirmed[triage.Flaky] != 1 {
			t.Errorf("flaky %d, 분포 %+v", s.FlakyTCs, s.Causes)
		}
	})
	t.Run("seed_only", func(t *testing.T) {
		r := run(t, "r1", runner.ModeSeed, judge.Fail)
		r.Failures = []triage.Failure{{TC: "demo-a", Candidate: triage.Flaky}}
		s := build(t, triage.Confirmed{Entries: []triage.Entry{{Run: "r1", TC: "demo-a", Cause: triage.Flaky}}}, r)
		if s.Runs != 0 || s.SeedRuns != 1 || s.TCRuns != 0 || len(s.Verdicts) != 0 ||
			s.FlakyTCs != 0 || len(s.Entries) != 0 || s.Causes.Total != 0 {
			t.Errorf("%+v", s)
		}
	})
	t.Run("no_results", func(t *testing.T) {
		s := build(t, triage.Confirmed{}, run(t, "r1", runner.ModeApproved), run(t, "r2", runner.ModeSeed))
		if s.NoResults != 2 || s.Runs != 0 || s.SeedRuns != 0 {
			t.Errorf("%+v", s)
		}
	})
	t.Run("guard_counts", func(t *testing.T) {
		seed, ok := run(t, "r1", runner.ModeSeed, judge.Pass), run(t, "r2", runner.ModeApproved, judge.Pass)
		guardFile(t, seed, `{"violations":[{"code":"disabled_test"},{"code":"disabled_test"}]}`)
		guardFile(t, ok, `{"violations":[]}`)
		g := build(t, triage.Confirmed{}, seed, ok).Guard
		if g.Checked != 2 || g.Violated != 1 || g.NotRun != 0 || !maps.Equal(g.Codes, map[string]int{"disabled_test": 2}) {
			t.Errorf("%+v", g)
		}
	})
	t.Run("guard_not_run", func(t *testing.T) {
		g := build(t, triage.Confirmed{}, run(t, "r1", runner.ModeApproved, judge.Pass)).Guard
		if g.NotRun != 1 || g.Checked != 0 {
			t.Errorf("%+v", g)
		}
	})
	t.Run("guard_unreadable", func(t *testing.T) {
		for _, content := range []string{"{", "{}", "null", `{"violations":null}`} {
			r := run(t, "r1", runner.ModeApproved, judge.Pass)
			guardFile(t, r, content)
			if _, err := Build([]triage.WeekRun{r}, 0, triage.Confirmed{Week: week}, nil, nil); err == nil {
				t.Errorf("%q를 받아들임", content)
			}
		}
		// 읽을 수 없는 파일은 없는 파일이 아니다.
		r := run(t, "r1", runner.ModeApproved, judge.Pass)
		if err := os.Mkdir(filepath.Join(r.Dir, "assertguard.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Build([]triage.WeekRun{r}, 0, triage.Confirmed{Week: week}, nil, nil); err == nil {
			t.Error("폴더인 assertguard.json을 받아들임")
		}
	})
	t.Run("unknown_values", func(t *testing.T) {
		for _, r := range []triage.WeekRun{
			run(t, "r1", "other", judge.Pass),
			run(t, "r1", runner.ModeApproved, "passed"),
		} {
			if _, err := Build([]triage.WeekRun{r}, 0, triage.Confirmed{Week: week}, nil, nil); err == nil {
				t.Errorf("%+v를 받아들임", r.Selection)
			}
		}
	})
	t.Run("unknown_failure", func(t *testing.T) {
		c := triage.Confirmed{Week: week, Entries: []triage.Entry{{Run: "r9", TC: "demo-a", Cause: triage.Product}}}
		if _, err := Build(nil, 0, c, nil, nil); !errors.Is(err, ErrConfirmed) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("unknown_env_bug", func(t *testing.T) {
		r := run(t, "r1", runner.ModeApproved, judge.Fail)
		r.Failures = []triage.Failure{{TC: "demo-a", Candidate: triage.Environment}}
		c := triage.Confirmed{Week: week, Entries: []triage.Entry{{Run: "r1", TC: "demo-a", Cause: triage.Environment, Bug: "none"}}}
		if _, err := Build([]triage.WeekRun{r}, 0, c, nil, nil); !errors.Is(err, ErrConfirmed) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("test_cases", func(t *testing.T) {
		s, err := Build(nil, 3, triage.Confirmed{Week: week}, []testcase.Case{
			{Audience: testcase.Agent, Status: testcase.Approved},
			{Audience: testcase.Human, Status: testcase.Approved},
			{Audience: testcase.Agent, Status: testcase.Draft},
			{Audience: testcase.Human, Status: testcase.Draft},
		}, nil)
		if err != nil || s.ApprovedAgent != 1 || s.ApprovedAll != 2 || s.Drafts != 2 || s.Excluded != 3 || s.Week != week {
			t.Errorf("%+v, %v", s, err)
		}
	})
}
