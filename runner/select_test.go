package runner

import (
	"errors"
	"regexp"
	"slices"
	"testing"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/testcase"
)

func tc(id string, audience testcase.Audience, status testcase.Status) testcase.Case {
	return testcase.Case{ID: id, Audience: audience, Status: status, Digest: id + "-digest"}
}

func approved(id string) testcase.Case { return tc(id, testcase.Agent, testcase.Approved) }

func test(id string) report.Test {
	return report.Test{TC: id, File: id + ".spec.ts", Title: "제목 " + id}
}

func TestSelect(t *testing.T) {
	seed := test(testcase.SeedID)
	for name, c := range map[string]struct {
		cases    []testcase.Case
		tests    []report.Test
		seed     bool
		selected []string
		excluded []Excluded
		mode     Mode
	}{
		"draft_excluded": {
			[]testcase.Case{approved("aa"), tc("bb", testcase.Agent, testcase.Draft)},
			[]report.Test{test("aa"), test("bb")}, false,
			[]string{"aa"}, []Excluded{{"bb", "draft"}}, ModeApproved,
		},
		"human_excluded": {
			[]testcase.Case{approved("aa"), tc("bb", testcase.Human, testcase.Approved)},
			[]report.Test{test("aa"), test("bb")}, false,
			[]string{"aa"}, []Excluded{{"bb", "human"}}, ModeApproved,
		},
		"unregistered_excluded": {
			[]testcase.Case{approved("aa")},
			[]report.Test{seed, test("aa"), test("zz")}, false,
			[]string{"aa"}, []Excluded{{"demo-open", "no_case"}, {"zz", "no_case"}}, ModeApproved,
		},
		"seed_only_when_empty": {
			[]testcase.Case{approved("aa")},
			[]report.Test{seed, test("aa")}, true,
			[]string{"aa"}, []Excluded{{"demo-open", "no_case"}}, ModeApproved,
		},
		"seed": {
			[]testcase.Case{tc("bb", testcase.Agent, testcase.Draft)},
			[]report.Test{seed, test("bb")}, true,
			[]string{"demo-open"}, []Excluded{{"bb", "draft"}}, ModeSeed,
		},
	} {
		t.Run(name, func(t *testing.T) {
			selected, excluded, mode, err := Select(c.cases, c.tests, c.seed)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ids(selected), c.selected) || !slices.Equal(excluded, c.excluded) || mode != c.mode {
				t.Errorf("Select() = %q, %v, %q", ids(selected), excluded, mode)
			}
		})
	}
	// input은 승인된 TC 쪽 입력 오류(종료 코드 2)인지다.
	for name, c := range map[string]struct {
		cases []testcase.Case
		tests []report.Test
		seed  bool
		input bool
	}{
		"none_approved":                 {[]testcase.Case{tc("bb", testcase.Agent, testcase.Draft)}, []report.Test{seed, test("bb")}, false, false},
		"no_seed_test":                  {nil, []report.Test{test("bb")}, true, false},
		"approved_without_test":         {[]testcase.Case{approved("aa"), approved("cc")}, []report.Test{test("aa")}, false, true},
		"approved_without_test_no_seed": {[]testcase.Case{approved("aa")}, []report.Test{seed}, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			selected, _, _, err := Select(c.cases, c.tests, c.seed)
			if err == nil || errors.Is(err, ErrInput) != c.input || len(selected) != 0 {
				t.Errorf("Select() = %v, %v", selected, err)
			}
		})
	}
}

func TestGrep(t *testing.T) {
	tests := []report.Test{
		{File: "sub/a.spec.ts", Suites: []string{"주문 (a|b)", "결제"}, Title: "제목 [1]+"},
		{File: "b.spec.ts", Title: "값 $1.?*{2}^\\"},
	}
	grep := regexp.MustCompile(Grep(tests))
	for name, want := range map[string]bool{
		"chromium sub/a.spec.ts 주문 (a|b) 결제 제목 [1]+":                        true,
		"chromium sub/a.spec.ts 주문 (a|b) @group 결제 @x 제목 [1]+ @smoke @fast": true,
		"chromium b.spec.ts 값 $1.?*{2}^\\":                                  true,
		"chromium sub/a.spec.ts 주문 (a|b) 결제 제목 [1]+ 더":                      false,
		"chromium sub/a.spec.ts 주문 (a|b) 결제 제목 11":                          false,
		"chromium sub/a.spec.ts 주문 a 결제 제목 [1]+":                            false,
		"chromium sub/aXspec.ts 주문 (a|b) 결제 제목 [1]+":                        false,
		"firefox b.spec.ts 값 $1.?*{2}^\\":                                   false,
		"xchromium b.spec.ts 값 $1.?*{2}^\\":                                 false,
		"chromium c.spec.ts b.spec.ts 값 $1.?*{2}^\\":                        false,
	} {
		if got := grep.MatchString(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
	// 이름 없는 describe는 공백을 남기지 않는다. 그 describe의 태그와 빈 테스트 제목은 남는다.
	unnamed := regexp.MustCompile(Grep([]report.Test{
		{File: "c.spec.ts", Suites: []string{""}, Title: "맨 앞"},
		{File: "c.spec.ts", Suites: []string{"바깥", ""}, Title: "안"},
		{File: "c.spec.ts", Suites: []string{""}, Title: ""},
	}))
	for name, want := range map[string]bool{
		"chromium c.spec.ts 맨 앞":           true,
		"chromium c.spec.ts @top 맨 앞":      true,
		"chromium c.spec.ts 바깥 @inner 안":   true,
		"chromium c.spec.ts ":              true,
		"chromium c.spec.ts  맨 앞":          false,
		"chromium c.spec.ts 바깥  안":         false,
		"chromium c.spec.ts":               false,
		"chromium c.spec.ts 다른 describe 안": false,
	} {
		if got := unnamed.MatchString(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
	if regexp.MustCompile(Grep(nil)).MatchString("chromium b.spec.ts x") {
		t.Error("빈 목록의 식이 테스트를 고름")
	}
}
