package mutate

import (
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/judge"
)

func TestMarkdown(t *testing.T) {
	got := Markdown(Report{
		RunID: "r1",
		Rows: []Row{
			{TC: "b-tc", Operator: "event_path", Target: "events[0]", Before: "/a|b", After: "/uiqa-mutated/a|b",
				Outcome: Survived, Verdict: judge.Pass},
			{TC: "a-tc", Operator: "event_method", Target: "events[0]", Outcome: Detected, Verdict: judge.Fail},
			{TC: "a-tc", Operator: "screen_blank", Target: "screens[done]", Before: "기준 화면", After: "단색",
				Outcome: Survived, Verdict: judge.NeedsCheck, Codes: []string{"screen_diff_small"}},
		},
		Unordered:  []string{"a-tc"},
		Unmeasured: []Unmeasured{{"c-tc", judge.Fail}},
	})
	for _, want := range []string{
		"- 뒤집은 것 3개: 잡음 1, 살아남음 2, 판정 불가 0\n",
		"| a-tc | 2 | 1 | 1 | 0 |\n| b-tc | 1 | 0 | 1 | 0 |\n",
		`| b-tc | event_path | events[0] | /a\|b | /uiqa-mutated/a\|b | pass |  |`,
		"| a-tc | screen_blank | screens[done] | 기준 화면 | 단색 | needs_check | screen_diff_small |\n",
		"### 순서를 보지 않는 TC\n\n- a-tc\n",
		"### 재지 않은 TC\n\n- c-tc: 원래 판정 fail\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q가 없음:\n%s", want, got)
		}
	}
	if empty := Markdown(Report{RunID: "r1"}); strings.Count(empty, "- 없음\n") != 3 {
		t.Errorf("빈 보고:\n%s", empty)
	}
}
