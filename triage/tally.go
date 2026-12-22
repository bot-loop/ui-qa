package triage

import (
	"fmt"

	"github.com/bot-loop/ui-qa/runner"
)

// Distribution은 원인별 실패 수다. 확정과 후보는 섞어 세지 않는다.
type Distribution struct {
	Total     int
	Confirmed map[Cause]int
	Pending   map[Cause]int // 확정하지 않은 실패의 후보
}

// Unconfirmed는 확정하지 않은 실패 하나다.
type Unconfirmed struct {
	Run, TC   string
	Candidate Cause
}

type key struct{ run, tc string }

func causes(c Confirmed) map[key]Cause {
	out := map[key]Cause{}
	for _, e := range c.Entries {
		out[key{e.Run, e.TC}] = e.Cause
	}
	return out
}

// Pending은 확정할 실패를 실행 순서로 돌려준다. seed 실행은 뺀다.
func Pending(runs []WeekRun, c Confirmed) []Unconfirmed {
	confirmed := causes(c)
	var out []Unconfirmed
	for _, r := range runs {
		if r.Selection.Mode == runner.ModeSeed {
			continue
		}
		for _, f := range r.Failures {
			if _, ok := confirmed[key{r.Selection.RunID, f.TC}]; !ok {
				out = append(out, Unconfirmed{r.Selection.RunID, f.TC, f.Candidate})
			}
		}
	}
	return out
}

// Tally는 seed가 아닌 실행의 실패를 센다. 그 주의 실행에 없는 실패의 확정은 오류다.
func Tally(runs []WeekRun, c Confirmed) (Distribution, error) {
	d := Distribution{Confirmed: map[Cause]int{}, Pending: map[Cause]int{}}
	confirmed := causes(c)
	found := map[key]bool{}
	for _, r := range runs {
		for _, f := range r.Failures {
			k := key{r.Selection.RunID, f.TC}
			found[k] = true
			if r.Selection.Mode == runner.ModeSeed {
				continue
			}
			d.Total++
			if cause, ok := confirmed[k]; ok {
				d.Confirmed[cause]++
			}
		}
	}
	for _, e := range c.Entries {
		if !found[key{e.Run, e.TC}] {
			return Distribution{}, fmt.Errorf("그 주의 실행에 없는 실패를 확정함: run %s, tc %s", e.Run, e.TC)
		}
	}
	for _, u := range Pending(runs, c) {
		d.Pending[u.Candidate]++
	}
	return d, nil
}
