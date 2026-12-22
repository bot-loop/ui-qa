package guard

import (
	"errors"
	"fmt"
	"html"
	"strings"
)

// 표 한 칸의 상한. 긴 줄로 CI 요약 상한을 넘겨 목록이 사라지지 않게 한다.
const maxCell = 300

// HTML 태그 사이의 글도 Markdown으로 읽혀 링크와 이미지가 될 수 있어 문자 참조로 바꾼다.
var cellEscaper = strings.NewReplacer(
	"\r", " ", "\n", " ", "|", "&#124;", "[", "&#91;", "]", "&#93;",
	"*", "&#42;", "_", "&#95;", "`", "&#96;", "~", "&#126;", `\`, "&#92;",
)

// cell은 PR에서 온 문구를 표 칸에 넣을 모양으로 바꾼다.
func cell(text string) string {
	if text == "" {
		return ""
	}
	if r := []rune(text); len(r) > maxCell {
		text = string(r[:maxCell]) + "…"
	}
	return "<code>" + cellEscaper.Replace(html.EscapeString(text)) + "</code>"
}

// Summary는 승인 여부, 위반, 선택자 변경, 확인 목록을 Markdown으로 쓴다.
// approver와 err는 CheckApproval의 결과다. 위반이 없으면 CheckApproval을 부르지 않는다.
func Summary(r Report, approver string, err error) string {
	var b strings.Builder
	b.WriteString("## 단언 보호\n\n")
	switch {
	case errors.Is(err, ErrNotApproved):
		fmt.Fprintf(&b, "- 결과: 승인 없음\n- 이유: %s\n", cell(err.Error()))
	case err != nil:
		fmt.Fprintf(&b, "- 결과: 확인 실패\n- 이유: %s\n", cell(err.Error()))
	case len(r.Violations) == 0:
		b.WriteString("- 결과: 위반 없음\n")
	default:
		fmt.Fprintf(&b, "- 결과: 승인됨\n- 승인한 사람: %s\n", cell(approver))
	}
	for _, list := range []struct {
		title    string
		findings []Finding
	}{
		{"위반", r.Violations},
		{"선택자 변경", r.Selectors},
		{"확인 목록", r.Review},
	} {
		fmt.Fprintf(&b, "\n### %s %d건\n", list.title, len(list.findings))
		if len(list.findings) == 0 {
			continue
		}
		b.WriteString("\n| 코드 | 파일 | 줄 | 이전 | 이후 |\n|---|---|---|---|---|\n")
		for _, f := range list.findings {
			fmt.Fprintf(&b, "| %s | %s | %d | %s | %s |\n", f.Code, cell(f.Path), f.Line, cell(f.Before), cell(f.After))
		}
	}
	return b.String()
}
