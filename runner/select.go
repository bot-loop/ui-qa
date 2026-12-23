package runner

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/testcase"
)

// Select는 승인된 에이전트용 TC의 테스트를 고른다. 승인된 TC가 0개이면 오류이고,
// seedWhenEmpty면 seed 테스트 하나를 고른다. 뺀 TC와 테스트는 이유와 함께 id 순으로 돌려준다.
func Select(cases []testcase.Case, tests []report.Test, seedWhenEmpty bool) ([]report.Test, []Excluded, Mode, error) {
	byTC := map[string]report.Test{}
	for _, t := range tests {
		byTC[t.TC] = t
	}
	registered := map[string]bool{}
	excluded := []Excluded{}
	var approved []string
	for _, c := range cases {
		registered[c.ID] = true
		switch {
		case c.Audience != testcase.Agent:
			excluded = append(excluded, Excluded{c.ID, "human"})
		case c.Status != testcase.Approved:
			excluded = append(excluded, Excluded{c.ID, "draft"})
		default:
			approved = append(approved, c.ID)
		}
	}

	mode, wanted := ModeApproved, approved
	if len(approved) == 0 {
		if !seedWhenEmpty {
			return nil, nil, "", errors.New("승인된 에이전트용 TC가 0개")
		}
		mode, wanted = ModeSeed, []string{testcase.SeedID}
	}
	var selected []report.Test
	var missing []string
	for _, id := range wanted {
		t, ok := byTC[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		selected = append(selected, t)
	}
	if len(missing) > 0 {
		// seed 테스트가 없는 것은 입력이 아니라 실행 환경의 문제다.
		if mode == ModeSeed {
			return nil, nil, "", fmt.Errorf("seed 테스트 %s가 없음", testcase.SeedID)
		}
		return nil, nil, "", fmt.Errorf("%w: 테스트가 없음: %s", ErrInput, strings.Join(missing, ", "))
	}
	for _, t := range tests {
		if !registered[t.TC] && (mode != ModeSeed || t.TC != testcase.SeedID) {
			excluded = append(excluded, Excluded{t.TC, "no_case"})
		}
	}
	slices.SortFunc(excluded, func(a, b Excluded) int { return cmp.Compare(a.ID, b.ID) })
	return selected, excluded, mode, nil
}

// tags는 제목 뒤에 붙는 태그 자리다.
const tags = `(?: @\S+)*`

// Grep은 tests의 이름 전체에 맞는 --grep 식이다. Playwright는
// "<project> <파일> <describe 제목들> <제목>"을 이어 비교하고 태그는 붙은 제목 뒤에 둔다.
// 대소문자를 구분하지 않으므로 고른 결과는 목록으로 다시 확인해야 한다.
func Grep(tests []report.Test) string {
	alternatives := make([]string, len(tests))
	for i, t := range tests {
		var b strings.Builder
		b.WriteString(regexp.QuoteMeta("chromium " + t.File))
		for _, title := range t.Suites {
			// 이름 없는 describe는 공백 없이 태그만 남긴다.
			if title != "" {
				b.WriteString(" " + regexp.QuoteMeta(title))
			}
			b.WriteString(tags)
		}
		b.WriteString(" " + regexp.QuoteMeta(t.Title) + tags)
		alternatives[i] = b.String()
	}
	return "^(?:" + strings.Join(alternatives, "|") + ")$"
}
