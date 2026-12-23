// Package weekly는 한 주의 저장된 실행 결과를 모아 주간 보고를 만든다.
// 계약은 docs/design/v0.2.md의 #13 절.
package weekly

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/bot-loop/ui-qa/guard"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
)

// ErrConfirmed는 확정 내용이 그 주의 실행과 맞지 않는 오류다.
var ErrConfirmed = errors.New("확정 내용 오류")

var verdicts = []judge.Verdict{judge.Pass, judge.Fail, judge.Undecidable, judge.NeedsCheck}

// Guard는 실행에 남은 단언 보호 검사 결과의 집계다. seed와 approved 실행을 모두 센다.
type Guard struct {
	Checked, Violated, NotRun int
	Codes                     map[string]int // 위반 코드별 개수
}

// Summary는 주간 보고의 숫자다. Runs, SeedRuns, NoResults는 겹치지 않는다.
type Summary struct {
	Week                      triage.Week
	Runs, SeedRuns, NoResults int
	Excluded                  int // selection.json이 없는 폴더
	TCRuns                    int // approved 실행의 판정 결과 수
	Verdicts                  map[judge.Verdict]int
	Causes                    triage.Distribution
	// FlakyTCs는 TC 실행에 대한 flaky 확정 수다. 결과가 없는 실행(_run)의 확정은 TC 실행이 아니라 뺀다.
	FlakyTCs                   int
	Entries                    []triage.Entry // 센 실패의 확정
	Pending                    []triage.Unconfirmed
	Guard                      Guard
	ApprovedAgent, ApprovedAll int
	Drafts                     int
	EnvGroups                  []triage.EnvGroup // 이 주에 난 환경 버그
	EnvUnlinked                []triage.EnvHit
	EnvQuiet                   []triage.EnvBug // 고치지 않았고 이 주에는 나지 않은 버그
}

// Build는 그 주(c.Week)의 실행을 센다. excluded는 selection.json이 없는 폴더 수다.
func Build(runs []triage.WeekRun, excluded int, c triage.Confirmed, cases []testcase.Case,
	bugs []triage.EnvBug) (Summary, error) {
	s := Summary{
		Week: c.Week, Excluded: excluded,
		Verdicts: map[judge.Verdict]int{}, Guard: Guard{Codes: map[string]int{}},
	}
	causes, err := triage.Tally(runs, c)
	if err != nil {
		return Summary{}, fmt.Errorf("%w: %w", ErrConfirmed, err)
	}
	s.Causes, s.Pending = causes, triage.Pending(runs, c)
	if s.EnvGroups, s.EnvUnlinked, err = triage.GroupEnvironment(runs, c, bugs); err != nil {
		return Summary{}, fmt.Errorf("%w: %w", ErrConfirmed, err)
	}
	for _, b := range bugs {
		if b.FixedAt.IsZero() && !slices.ContainsFunc(s.EnvGroups, func(g triage.EnvGroup) bool { return g.Key == b.ID }) {
			s.EnvQuiet = append(s.EnvQuiet, b)
		}
	}

	counted := map[string]bool{} // seed가 아닌 실행
	for _, r := range runs {
		mode := r.Selection.Mode
		if mode != runner.ModeApproved && mode != runner.ModeSeed {
			return Summary{}, fmt.Errorf("%q: 모르는 실행 방식 %q", r.Dir, mode)
		}
		counted[r.Selection.RunID] = mode != runner.ModeSeed
		if err := s.Guard.add(r.Dir); err != nil {
			return Summary{}, err
		}
		switch {
		case len(r.Results) == 0:
			s.NoResults++
		case mode == runner.ModeSeed:
			s.SeedRuns++
		default:
			s.Runs++
			for _, result := range r.Results {
				if !slices.Contains(verdicts, result.Verdict) {
					return Summary{}, fmt.Errorf("%q: 모르는 판정 %q", r.Dir, result.Verdict)
				}
				s.TCRuns++
				s.Verdicts[result.Verdict]++
			}
		}
	}
	for _, e := range c.Entries {
		if !counted[e.Run] {
			continue
		}
		s.Entries = append(s.Entries, e)
		if e.Cause == triage.Flaky && e.TC != triage.RunTC {
			s.FlakyTCs++
		}
	}
	for _, tc := range cases {
		switch tc.Status {
		case testcase.Approved:
			s.ApprovedAll++
			if tc.Audience == testcase.Agent {
				s.ApprovedAgent++
			}
		case testcase.Draft:
			s.Drafts++
		}
	}
	return s, nil
}

// add는 dir/assertguard.json 하나를 센다. 파일이 없으면 검사하지 않은 실행이다.
func (g *Guard) add(dir string) error {
	path := filepath.Join(dir, "assertguard.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		g.NotRun++
		return nil
	}
	if err != nil {
		return err
	}
	var report guard.Report
	if err := json.Unmarshal(data, &report); err != nil {
		return fmt.Errorf("%q를 해석하지 못함: %w", path, err)
	}
	// 검사 명령은 위반이 없어도 빈 배열을 쓴다.
	if report.Violations == nil {
		return fmt.Errorf("%q에 violations가 없음", path)
	}
	g.Checked++
	if len(report.Violations) > 0 {
		g.Violated++
	}
	for _, f := range report.Violations {
		g.Codes[f.Code]++
	}
	return nil
}
