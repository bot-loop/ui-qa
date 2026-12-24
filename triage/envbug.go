package triage

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"github.com/bot-loop/ui-qa/runner"
)

// EnvBug는 사람이 등록한 환경 버그다.
type EnvBug struct {
	ID      string
	Symptom Symptom   // 비면 확정 항목의 bug로만 이어진다
	Issue   string    // 고치는 이슈의 주소. 아직 없으면 ""
	FixedAt time.Time // 고치지 않았으면 0
	Note    string
}

// EnvBugsPath는 확정 파일 폴더 아래의 등록 파일이다. triage/*.yaml은 주간 확정 파일이라 폴더를 나눈다.
func EnvBugsPath(dir string) string { return filepath.Join(dir, "bugs", "environment.yaml") }

var (
	bugIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	issuePattern = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/issues/[1-9][0-9]*$`)
)

// LoadEnvBugs는 등록 파일을 읽고 검사한다. 파일이 없으면 0개다.
func LoadEnvBugs(path string) ([]EnvBug, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	bugs, err := parseEnvBugs(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return bugs, nil
}

func parseEnvBugs(data []byte) ([]EnvBug, error) {
	var f struct {
		Version *int `yaml:"version"`
		Bugs    []struct {
			ID      string  `yaml:"id"`
			Symptom Symptom `yaml:"symptom"`
			Issue   string  `yaml:"issue"`
			FixedAt string  `yaml:"fixed_at"`
			Note    string  `yaml:"note"`
		} `yaml:"bugs"`
	}
	if err := yaml.Load(data, &f, yaml.WithKnownFields()); err != nil {
		return nil, err
	}
	if f.Version == nil || *f.Version != 1 {
		return nil, errors.New("version은 1이어야 함")
	}
	var out []EnvBug
	ids, symptoms := map[string]bool{}, map[Symptom]bool{}
	for i, b := range f.Bugs {
		var fixed time.Time
		var timeErr error
		if b.FixedAt != "" {
			fixed, timeErr = time.Parse(time.RFC3339, b.FixedAt)
		}
		var problem string
		switch {
		case !bugIDPattern.MatchString(b.ID):
			problem = "id는 영문 소문자, 숫자, - 40자까지"
		case slices.Contains(Symptoms, Symptom(b.ID)):
			problem = "id가 증상 이름과 같음"
		case ids[b.ID]:
			problem = "같은 id가 반복됨"
		case b.Symptom != "" && !slices.Contains(Symptoms, b.Symptom):
			problem = "모르는 symptom"
		// 같은 증상의 버그가 둘이면 어느 쪽인지 규칙이 정할 수 없다. 한쪽은 확정 항목의 bug로 잇는다.
		case b.Symptom != "" && symptoms[b.Symptom]:
			problem = "같은 symptom이 반복됨"
		case b.Issue != "" && !issuePattern.MatchString(b.Issue):
			problem = "issue는 GitHub 이슈 주소"
		case timeErr != nil:
			problem = "fixed_at은 2026-12-24T09:00:00Z 형식"
		case strings.TrimSpace(b.Note) == "" || utf8.RuneCountInString(b.Note) > maxNote ||
			strings.ContainsFunc(b.Note, unicode.IsControl):
			problem = "note는 한 줄 1~200자"
		}
		if problem != "" {
			return nil, fmt.Errorf("bugs[%d]: %s", i, problem)
		}
		ids[b.ID], symptoms[b.Symptom] = true, true
		out = append(out, EnvBug{b.ID, b.Symptom, b.Issue, fixed, b.Note})
	}
	return out, nil
}

// EnvHit은 환경 탓으로 보는 실패 한 번이다.
type EnvHit struct {
	Run, TC   string
	At        time.Time // 실행을 시작한 시각
	Confirmed bool      // 사람이 environment로 확정함
	Symptom   Symptom   // 모르면 ""
}

// EnvGroup은 같은 버그로 보는 실패의 묶음이다. Hits는 시각 순서이고 비어 있지 않다.
type EnvGroup struct {
	Key  string  // 등록한 버그의 id. 등록하지 않았으면 증상
	Bug  *EnvBug // 등록하지 않았으면 nil
	Hits []EnvHit
}

// First와 Last는 읽은 실행 가운데 처음과 마지막으로 난 시각이다.
func (g EnvGroup) First() time.Time { return g.Hits[0].At }
func (g EnvGroup) Last() time.Time  { return g.Hits[len(g.Hits)-1].At }

// TCs는 실패한 TC를 이름 순서로 한 번씩 돌려준다.
func (g EnvGroup) TCs() []string {
	var out []string
	for _, h := range g.Hits {
		out = append(out, h.TC)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// AfterFix는 고친 뒤에 시작한 실행의 실패 수다.
func (g EnvGroup) AfterFix() int {
	if g.Bug == nil || g.Bug.FixedAt.IsZero() {
		return 0
	}
	n := 0
	for _, h := range g.Hits {
		if h.At.After(g.Bug.FixedAt) {
			n++
		}
	}
	return n
}

// GroupEnvironment는 환경 탓 실패를 버그별로 묶는다. unlinked는 증상도 버그도 몰라 묶지 못한 실패다.
//
// 사람이 environment로 확정한 실패와, 확정하지 않았지만 환경 규칙이 맞은 실패를 본다. 다시 실행해 통과한 실패도
// 환경 규칙이 맞았으면 넣는다. 다른 원인으로 확정한 실패는 뺀다.
func GroupEnvironment(runs []WeekRun, c Confirmed, bugs []EnvBug) (groups []EnvGroup, unlinked []EnvHit, err error) {
	byID, bySymptom := map[string]*EnvBug{}, map[Symptom]*EnvBug{}
	for i := range bugs {
		byID[bugs[i].ID] = &bugs[i]
		if bugs[i].Symptom != "" {
			bySymptom[bugs[i].Symptom] = &bugs[i]
		}
	}
	entries := map[key]Entry{}
	for _, e := range c.Entries {
		if e.Bug != "" && byID[e.Bug] == nil {
			return nil, nil, fmt.Errorf("등록하지 않은 환경 버그를 가리킴: run %s, tc %s, bug %s", e.Run, e.TC, e.Bug)
		}
		entries[key{e.Run, e.TC}] = e
	}

	found := map[string]*EnvGroup{}
	for _, r := range runs {
		if r.Selection.Mode == runner.ModeSeed {
			continue
		}
		for _, f := range r.Failures {
			hit := EnvHit{Run: r.Selection.RunID, TC: f.TC, At: r.Selection.StartedAt, Symptom: f.Symptom}
			if hit.Symptom == "" {
				hit.Symptom = ruleSymptom(f.Rules)
			}
			e, confirmed := entries[key{hit.Run, hit.TC}]
			if confirmed && e.Cause != Environment || !confirmed && hit.Symptom == "" {
				continue
			}
			hit.Confirmed = confirmed
			bug := byID[e.Bug]
			if bug == nil {
				bug = bySymptom[hit.Symptom]
			}
			name := string(hit.Symptom)
			if bug != nil {
				name = bug.ID
			}
			if name == "" {
				unlinked = append(unlinked, hit)
				continue
			}
			if found[name] == nil {
				found[name] = &EnvGroup{Key: name, Bug: bug}
			}
			found[name].Hits = append(found[name].Hits, hit)
		}
	}
	for _, g := range found {
		slices.SortStableFunc(g.Hits, func(a, b EnvHit) int {
			return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Run, b.Run), cmp.Compare(a.TC, b.TC))
		})
		groups = append(groups, *g)
	}
	slices.SortFunc(groups, func(a, b EnvGroup) int {
		return cmp.Or(cmp.Compare(len(b.Hits), len(a.Hits)), cmp.Compare(a.Key, b.Key))
	})
	return groups, unlinked, nil
}
