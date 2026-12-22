package mutate

import (
	"fmt"
	"slices"
	"strings"
)

// Markdown은 TC별 개수, 살아남은 것, 순서를 보지 않는 TC, 재지 않은 TC를 쓴다.
func Markdown(r Report) string {
	var tcs []string
	count := map[string]map[Outcome]int{}
	total := map[Outcome]int{}
	var survived []Row
	for _, row := range r.Rows {
		if count[row.TC] == nil {
			count[row.TC] = map[Outcome]int{}
			tcs = append(tcs, row.TC)
		}
		count[row.TC][row.Outcome]++
		total[row.Outcome]++
		if row.Outcome == Survived {
			survived = append(survived, row)
		}
	}
	slices.Sort(tcs)

	var b strings.Builder
	fmt.Fprintf(&b, "## 기대값 뒤집기 %s\n\n- 뒤집은 것 %d개: 잡음 %d, 살아남음 %d, 판정 불가 %d\n",
		r.RunID, len(r.Rows), total[Detected], total[Survived], total[Undecidable])
	if len(tcs) > 0 {
		b.WriteString("\n| TC | 뒤집은 것 | 잡음 | 살아남음 | 판정 불가 |\n|---|---|---|---|---|\n")
		for _, tc := range tcs {
			c := count[tc]
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %d |\n",
				tc, c[Detected]+c[Survived]+c[Undecidable], c[Detected], c[Survived], c[Undecidable])
		}
	}

	b.WriteString("\n### 살아남은 것\n\n")
	if len(survived) == 0 {
		b.WriteString("- 없음\n")
	} else {
		b.WriteString("| TC | 뒤집기 | 대상 | 원래 | 뒤집은 값 | 판정 | 이유 |\n|---|---|---|---|---|---|---|\n")
		for _, row := range survived {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", row.TC, row.Operator, row.Target,
				cell(row.Before), cell(row.After), row.Verdict, strings.Join(row.Codes, ", "))
		}
	}

	b.WriteString("\n### 순서를 보지 않는 TC\n\n")
	if len(r.Unordered) == 0 {
		b.WriteString("- 없음\n")
	}
	for _, tc := range r.Unordered {
		fmt.Fprintf(&b, "- %s\n", tc)
	}

	b.WriteString("\n### 재지 않은 TC\n\n")
	if len(r.Unmeasured) == 0 {
		b.WriteString("- 없음\n")
	}
	for _, u := range r.Unmeasured {
		fmt.Fprintf(&b, "- %s: 원래 판정 %s\n", u.TC, u.Verdict)
	}
	return b.String()
}

// cell은 기대값 파일의 문구가 표를 깨지 않게 한다.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(s)
}
