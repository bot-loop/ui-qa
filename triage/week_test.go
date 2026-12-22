package triage

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseWeek(t *testing.T) {
	for in, ok := range map[string]bool{
		"2026-W01": true, "2026-W53": true, "2025-W52": true,
		"2025-W53": false, "2026-W00": false, "2026-W54": false, "2026-W5": false, "2026-52": false, "": false,
	} {
		w, err := ParseWeek(in)
		if (err == nil) != ok || ok && w.String() != in {
			t.Errorf("ParseWeek(%q) = %v, %v", in, w, err)
		}
	}
}

func TestWeekContains(t *testing.T) {
	kst := time.FixedZone("KST", 9*3600)
	w := Week{2026, 52}
	for name, c := range map[string]struct {
		at   time.Time
		want bool
	}{
		"first_second":       {time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), true},
		"kst_monday_morning": {time.Date(2026, 12, 28, 8, 59, 0, 0, kst), true},
		"kst_before_start":   {time.Date(2026, 12, 21, 8, 59, 0, 0, kst), false},
		"last_second":        {time.Date(2026, 12, 27, 23, 59, 59, 0, time.UTC), true},
		"next_monday":        {time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := w.Contains(c.at); got != c.want {
				t.Errorf("Contains(%v) = %v", c.at, got)
			}
		})
	}
	for week, end := range map[Week]string{w: "2026-12-28", {2026, 53}: "2027-01-04", {2026, 1}: "2026-01-05", {2024, 1}: "2024-01-08"} {
		if got := week.End().Format(time.RFC3339); got != end+"T00:00:00Z" {
			t.Errorf("%v.End() = %s", week, got)
		}
	}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func selection(id, mode, at string) string {
	return `{"version":1,"run_id":"` + id + `","mode":"` + mode + `","started_at":"` + at + `"}`
}

const inWeek = "2026-12-23T00:00:00Z"

func TestLoadWeek(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "a1", "selection.json"), selection("a1", "approved", inWeek))
	put(t, filepath.Join(dir, "a1", "results.json"),
		`{"run_id":"a1","results":[{"tc":"demo-a","verdict":"fail"},{"tc":"demo-b","verdict":"undecidable"},{"tc":"demo-c","verdict":"pass"}]}`)
	put(t, filepath.Join(dir, "a1", "triage.json"),
		`{"version":1,"run_id":"a1","failures":[{"tc":"demo-a","verdict":"fail","candidate":"product","rules":["server_log"]}]}`)
	// artifact가 여럿이면 한 단계 아래에 있다.
	put(t, filepath.Join(dir, "a2", "ui-qa-evidence-a2", "selection.json"), selection("a2", "approved", inWeek))
	put(t, filepath.Join(dir, "a2", "ui-qa-spans-a2", "spans.jsonl"), "{}")
	put(t, filepath.Join(dir, "a1-r1", "selection.json"), selection("a1-r1", "rerun", inWeek))
	put(t, filepath.Join(dir, "old", "selection.json"), selection("old", "approved", "2026-12-14T00:00:00Z"))
	put(t, filepath.Join(dir, "seed", "selection.json"), selection("seed", "seed", inWeek))
	put(t, filepath.Join(dir, "spans-only", "spans.jsonl"), "{}")
	put(t, filepath.Join(dir, "_raw", "selection.json"), "{")
	put(t, filepath.Join(dir, ".hidden", "selection.json"), "{")

	runs, excluded, err := LoadWeek(dir, Week{2026, 52})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.Selection.RunID)
	}
	t.Run("rerun_excluded", func(t *testing.T) {
		if !reflect.DeepEqual(ids, []string{"a1", "a2", "seed"}) || excluded != 1 {
			t.Fatalf("실행 %q, 뺀 폴더 %d", ids, excluded)
		}
	})
	want := []Failure{
		{TC: "demo-a", Verdict: "fail", Candidate: Product, Rules: []string{"server_log"}},
		{TC: "demo-b", Verdict: "undecidable", Candidate: Unclassified, Rules: []string{}},
	}
	if !runs[0].HasResults || len(runs[0].Results) != 3 || !reflect.DeepEqual(runs[0].Failures, want) {
		t.Errorf("a1 = %+v", runs[0])
	}
	if runs[1].HasResults || len(runs[1].Failures) != 1 || runs[1].Failures[0].TC != RunTC ||
		runs[1].Failures[0].Candidate != Unclassified || runs[1].Dir != filepath.Join(dir, "a2", "ui-qa-evidence-a2") {
		t.Errorf("a2 = %+v", runs[1])
	}
}

func TestLoadWeekRejects(t *testing.T) {
	good := selection("a1", "approved", inWeek)
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"duplicate_run":  {map[string]string{"a1/selection.json": good, "b1/selection.json": good}, "두 번"},
		"broken":         {map[string]string{"a1/selection.json": "{"}, "해석하지 못함"},
		"no_started_at":  {map[string]string{"a1/selection.json": `{"version":1,"run_id":"a1"}`}, "started_at"},
		"bad_run_id":     {map[string]string{"a1/selection.json": selection("a|b", "approved", inWeek)}, "run_id"},
		"broken_results": {map[string]string{"a1/selection.json": good, "a1/results.json": "{"}, "해석하지 못함"},
		"other_results":  {map[string]string{"a1/selection.json": good, "a1/results.json": `{"run_id":"b1"}`}, "run_id"},
		"broken_triage":  {map[string]string{"a1/selection.json": good, "a1/triage.json": "{"}, "해석하지 못함"},
		"other_triage":   {map[string]string{"a1/selection.json": good, "a1/triage.json": `{"version":1,"run_id":"b1"}`}, "run_id"},
		"unknown_cause":  {map[string]string{"a1/selection.json": good, "a1/triage.json": `{"version":1,"run_id":"a1","failures":[{"tc":"demo-a","candidate":"bug"}]}`}, "모르는 후보"},
		"bad_tc":         {map[string]string{"a1/selection.json": good, "a1/results.json": `{"run_id":"a1","results":[{"tc":"a|b","verdict":"fail"}]}`}, "TC id"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, content := range c.files {
				put(t, filepath.Join(dir, file), content)
			}
			if _, _, err := LoadWeek(dir, Week{2026, 52}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("오류 %v", err)
			}
		})
	}
	if _, _, err := LoadWeek(filepath.Join(t.TempDir(), "none"), Week{2026, 52}); err == nil {
		t.Error("없는 폴더가 통과함")
	}
}
