package triage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/runner"
)

// Week는 UTC 기준 ISO 8601 주다.
type Week struct{ Year, Number int }

var weekPattern = regexp.MustCompile(`^([0-9]{4})-W([0-9]{2})$`)

// ParseWeek는 2026-W52 형식을 읽는다. 그 해에 없는 주는 오류다.
func ParseWeek(s string) (Week, error) {
	m := weekPattern.FindStringSubmatch(s)
	if m == nil {
		return Week{}, fmt.Errorf("주 형식은 2026-W52: %q", s)
	}
	year, _ := strconv.Atoi(m[1])
	number, _ := strconv.Atoi(m[2])
	// 12월 28일은 늘 그 해의 마지막 주에 있다.
	_, last := time.Date(year, time.December, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
	if number < 1 || number > last {
		return Week{}, fmt.Errorf("%d년에 없는 주: %q", year, s)
	}
	return Week{year, number}, nil
}

func (w Week) String() string { return fmt.Sprintf("%04d-W%02d", w.Year, w.Number) }

// Contains는 t가 이 주인지 확인한다.
func (w Week) Contains(t time.Time) bool {
	year, number := t.UTC().ISOWeek()
	return year == w.Year && number == w.Number
}

// End는 다음 주의 시작이다.
func (w Week) End() time.Time {
	// 1월 4일은 늘 첫 주에 있다.
	jan4 := time.Date(w.Year, time.January, 4, 0, 0, 0, 0, time.UTC)
	sinceMonday := (int(jan4.Weekday()) + 6) % 7
	return jan4.AddDate(0, 0, 7*w.Number-sinceMonday)
}

// WeekRun은 그 주의 실행 하나다. Failures는 결과의 실패에 triage.json의 후보를 붙인 것이다.
type WeekRun struct {
	Dir        string
	Selection  runner.Selection
	HasResults bool
	Results    []judge.Result
	Failures   []Failure
}

// LoadWeek는 dir/<이름>/과 dir/<이름>/<이름>/의 실행을 읽는다. 다시 실행은 뺀다.
// excluded는 selection.json이 없는 폴더 수다.
func LoadWeek(dir string, w Week) (runs []WeekRun, excluded int, err error) {
	folders, err := subfolders(dir)
	if err != nil {
		return nil, 0, err
	}
	seen := map[string]bool{}
	for _, folder := range folders {
		found, err := runFolders(folder)
		if err != nil {
			return nil, 0, err
		}
		if len(found) == 0 {
			excluded++
		}
		for _, runDir := range found {
			run := WeekRun{Dir: runDir}
			s := &run.Selection
			if _, err := readJSON(filepath.Join(runDir, "selection.json"), s); err != nil {
				return nil, 0, err
			}
			if s.Version != 1 || !runner.ValidRunID(s.RunID) || s.StartedAt.IsZero() {
				return nil, 0, fmt.Errorf("%q: selection.json의 version, run_id, started_at을 읽지 못함", runDir)
			}
			if seen[s.RunID] {
				return nil, 0, fmt.Errorf("같은 run_id가 두 번 있음: %s", s.RunID)
			}
			seen[s.RunID] = true
			if s.Mode == runner.ModeRerun || !w.Contains(s.StartedAt) {
				continue
			}
			if err := run.load(); err != nil {
				return nil, 0, fmt.Errorf("%q: %w", runDir, err)
			}
			runs = append(runs, run)
		}
	}
	return runs, excluded, nil
}

// load는 results.json과 triage.json을 읽어 Failures를 채운다.
func (r *WeekRun) load() error {
	var results judge.Run
	var err error
	if r.HasResults, err = readJSON(filepath.Join(r.Dir, "results.json"), &results); err != nil {
		return err
	}
	if r.HasResults && results.RunID != r.Selection.RunID {
		return errors.New("results.json의 run_id가 selection.json과 다름")
	}
	r.Results = results.Results

	var classified Classified
	found, err := readJSON(filepath.Join(r.Dir, "triage.json"), &classified)
	if err != nil {
		return err
	}
	if found && (classified.Version != 1 || classified.RunID != r.Selection.RunID) {
		return errors.New("triage.json의 version이나 run_id가 다름")
	}
	candidates := map[string]Failure{}
	for _, f := range classified.Failures {
		if !slices.Contains(Causes, f.Candidate) {
			return fmt.Errorf("triage.json의 모르는 후보: %q", f.Candidate)
		}
		if f.Symptom != "" && !slices.Contains(Symptoms, f.Symptom) {
			return fmt.Errorf("triage.json의 모르는 증상: %q", f.Symptom)
		}
		candidates[f.TC] = f
	}

	// 판정 결과가 없는 실행은 실패 하나로 센다.
	if len(r.Results) == 0 {
		r.Failures = []Failure{{TC: RunTC, Candidate: Unclassified, Rules: []string{}}}
		return nil
	}
	for _, result := range r.Results {
		if !failed(result.Verdict) {
			continue
		}
		if !judge.ValidID(result.TC) {
			return fmt.Errorf("results.json의 TC id 형식 오류: %q", result.TC)
		}
		f, ok := candidates[result.TC]
		if !ok {
			f = Failure{TC: result.TC, Verdict: result.Verdict, Candidate: Unclassified, Rules: []string{}}
		}
		r.Failures = append(r.Failures, f)
	}
	return nil
}

// subfolders는 dir의 폴더다. _나 .으로 시작하는 폴더는 보지 않는다.
func subfolders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), "_") && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}

// runFolders는 folder가 실행 폴더면 그것을, 아니면 바로 아래의 실행 폴더를 돌려준다.
func runFolders(folder string) ([]string, error) {
	has := func(dir string) (bool, error) {
		_, err := os.Stat(filepath.Join(dir, "selection.json"))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return err == nil, err
	}
	if ok, err := has(folder); ok || err != nil {
		return []string{folder}, err
	}
	below, err := subfolders(folder)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, dir := range below {
		ok, err := has(dir)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, dir)
		}
	}
	return out, nil
}

// readJSON은 파일이 없으면 found가 false다.
func readJSON(path string, v any) (found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%q를 해석하지 못함: %w", path, err)
	}
	return true, nil
}
