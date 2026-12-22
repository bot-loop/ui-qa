package triage

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bot-loop/ui-qa/runner"
)

func weekRun(id string, mode runner.Mode, failures ...Failure) WeekRun {
	return WeekRun{Selection: runner.Selection{RunID: id, Mode: mode}, Failures: failures}
}

func TestTally(t *testing.T) {
	runs := []WeekRun{
		weekRun("a1", runner.ModeApproved, Failure{TC: "demo-a", Candidate: Product}, Failure{TC: "demo-b", Candidate: Flaky}),
		weekRun("s1", runner.ModeSeed, Failure{TC: "demo-open", Candidate: Environment}),
	}
	t.Run("pending_not_counted", func(t *testing.T) {
		c := Confirmed{Entries: []Entry{{Run: "a1", TC: "demo-a", Cause: Automation}}}
		d, err := Tally(runs, c)
		if err != nil {
			t.Fatal(err)
		}
		if d.Total != 2 || !maps.Equal(d.Confirmed, map[Cause]int{Automation: 1}) || !maps.Equal(d.Pending, map[Cause]int{Flaky: 1}) {
			t.Errorf("분포 %+v", d)
		}
		if got := Pending(runs, c); !slices.Equal(got, []Unconfirmed{{"a1", "demo-b", Flaky}}) {
			t.Errorf("미확정 %+v", got)
		}
	})
	t.Run("seed_not_counted", func(t *testing.T) {
		// seed 실행의 실패는 세지 않지만 그 확정은 없는 실패가 아니다.
		d, err := Tally(runs, Confirmed{Entries: []Entry{{Run: "s1", TC: "demo-open", Cause: Environment}}})
		if err != nil || d.Total != 2 || len(d.Confirmed) != 0 || d.Pending[Environment] != 0 {
			t.Errorf("분포 %+v, %v", d, err)
		}
	})
	t.Run("unknown_failure", func(t *testing.T) {
		for _, e := range []Entry{{Run: "a2", TC: "demo-a", Cause: Product}, {Run: "a1", TC: "demo-c", Cause: Product}} {
			if _, err := Tally(runs, Confirmed{Entries: []Entry{e}}); err == nil {
				t.Errorf("%+v가 통과함", e)
			}
		}
	})
	t.Run("no_results", func(t *testing.T) {
		dir := t.TempDir()
		put(t, filepath.Join(dir, "a1", "selection.json"), selection("a1", "approved", inWeek))
		put(t, filepath.Join(dir, "a2", "selection.json"), selection("a2", "approved", inWeek))
		put(t, filepath.Join(dir, "a2", "results.json"), `{"run_id":"a2","results":[]}`)
		loaded, _, err := LoadWeek(dir, Week{2026, 52})
		if err != nil {
			t.Fatal(err)
		}
		d, err := Tally(loaded, Confirmed{Entries: []Entry{{Run: "a1", TC: RunTC, Cause: Environment}}})
		if err != nil || d.Total != 2 || d.Confirmed[Environment] != 1 || d.Pending[Unclassified] != 1 {
			t.Errorf("분포 %+v, %v", d, err)
		}
	})
}
