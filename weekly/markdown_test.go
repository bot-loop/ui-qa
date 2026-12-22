package weekly

import (
	"os"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
)

// TestMarkdownGolden은 고정 자료를 읽어 만든 보고가 testdata/want.md와 같은지 본다.
func TestMarkdownGolden(t *testing.T) {
	runs, excluded, err := triage.LoadWeek("testdata/runs", week)
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := triage.LoadConfirmed("testdata/2026-W50.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cases, problems, err := testcase.Load("testdata/tc")
	if err != nil || len(problems) > 0 {
		t.Fatal(problems, err)
	}
	s, err := Build(runs, excluded, confirmed, cases)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/want.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := Markdown(s); got != string(want) {
		t.Errorf("보고가 want.md와 다름:\n%s", got)
	}
}

func TestMarkdown(t *testing.T) {
	t.Run("zero_denominator", func(t *testing.T) {
		got := Markdown(Summary{Week: week})
		for _, row := range []string{"| flaky율(확정) |", "| 위반이 나온 실행 / 검사한 실행 |", "| 에이전트 TC 비율(approved 가운데 agent) |"} {
			if !strings.Contains(got, "\n"+row+" 계산하지 않음(0건) |\n") {
				t.Errorf("%s 줄이 다름:\n%s", row, got)
			}
		}
		if strings.Contains(got, "NaN") || strings.Contains(got, "Inf") {
			t.Error(got)
		}
	})
	t.Run("note_escaped", func(t *testing.T) {
		const note = "a|b\nc <img src=x> [링크](http://x) **굵게** _기울임_ `코드` ~~취소~~ \\| @name"
		got := Markdown(Summary{
			Week:    week,
			Entries: []triage.Entry{{Run: "r1", TC: "demo-a", Cause: triage.Product, Note: note}},
			Guard:   Guard{Codes: map[string]int{"x|<b>": 1}},
		})
		for _, want := range []string{
			"| r1 | demo-a | product | <code>a&#124;b c &lt;img src=x&gt; &#91;링크&#93;(http://x) " +
				"&#42;&#42;굵게&#42;&#42; &#95;기울임&#95; &#96;코드&#96; &#126;&#126;취소&#126;&#126; &#92;&#124; @name</code> |\n",
			"| 위반 코드 <code>x&#124;&lt;b&gt;</code> | 1 |\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%q가 없음:\n%s", want, got)
			}
		}
	})
}
