package report

import (
	"slices"
	"testing"
)

func TestCheck(t *testing.T) {
	// testdata는 Playwright 1.66.1이 낸 보고서에서 로컬 경로를 지운 것이다.
	for name, want := range map[string][]string{
		"mixed":       {},
		"all_skipped": {"skipped demo-a", "skipped demo-b"},
		"test_fail":   {"expected_failure demo-a"},
		"no_tests":    {"run_error ", "no_tests "},
		"forbid_only": {"run_error ", "no_tests "},
		"retried":     {"retried demo-retry"},
		"annotations": {"duplicate_tc demo-dup", "no_tc "},
	} {
		t.Run(name, func(t *testing.T) {
			r, loaded, err := Load("testdata/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, p := range Check(r) {
				got = append(got, p.Code+" "+p.TC)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("Check() = %q, want %q", got, want)
			}
			if !slices.Equal(loaded, Check(r)) {
				t.Errorf("Load()의 문제가 Check()와 다름: %+v", loaded)
			}
		})
	}
}
