package guard

import (
	"errors"
	"strings"
	"testing"
)

func TestSummary(t *testing.T) {
	report := newReport()
	report.Violations = []Finding{{
		Code: codeAssertionChanged, Path: "e2e/tests/a|b.spec.ts", Line: 3,
		Before: "<img src=x>\n[link](u) `c`", After: strings.Repeat("가", maxCell+1),
	}}
	report.Selectors = []Finding{{Code: codeActionSelector, Path: "s.spec.ts", Line: 4}}
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, "- 결과: 승인됨\n- 승인한 사람: <code>owner</code>\n"},
		{notApproved("x"), "- 결과: 승인 없음\n"},
		{errors.New("<b>"), "- 결과: 확인 실패\n- 이유: <code>&lt;b&gt;</code>\n"},
	} {
		got := Summary(report, "owner", c.err)
		for _, want := range []string{
			c.want,
			"### 위반 1건\n", "### 선택자 변경 1건\n", "### 확인 목록 0건\n",
			"| assertion_changed | <code>e2e/tests/a&#124;b.spec.ts</code> | 3 | " +
				"<code>&lt;img src=x&gt; &#91;link&#93;(u) &#96;c&#96;</code> | <code>" + strings.Repeat("가", maxCell) + "…</code> |\n",
			"| action_selector | <code>s.spec.ts</code> | 4 |  |  |\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("err=%v: %q가 없음\n%s", c.err, want, got)
			}
		}
	}
	if got := Summary(newReport(), "", nil); !strings.Contains(got, "- 결과: 위반 없음\n") || strings.Contains(got, "승인한 사람") {
		t.Errorf("위반 없음 요약: %s", got)
	}
}
