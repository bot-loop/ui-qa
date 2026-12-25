package issuedraft

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/bot-loop/ui-qa/judge"
)

const maxLogLines = 50

// detailCodes의 detail만 본문에 넣는다. 다른 코드의 detail에는 로컬 경로가 들어갈 수 있다.
var detailCodes = []string{"missing", "mismatch", "out_of_order", "unexpected_write"}

// span은 s를 한 줄의 인라인 코드로 만든다. 코드 안의 @는 알림을 만들지 않는다.
func span(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || s == "" {
		s = " " + s + " "
	}
	return fence + s + fence
}

// block은 s를 네 칸 들여 쓴 코드로 만든다. CR 하나도 Markdown에서는 줄바꿈이다.
func block(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	var b strings.Builder
	for line := range strings.SplitSeq(strings.Trim(s, "\n"), "\n") {
		b.WriteString("    " + line + "\n")
	}
	return b.String()
}

func orUnknown(s string) string {
	if s == "" {
		return "알 수 없음"
	}
	return span(s)
}

func body(in Input) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	section := func(name string) { line("\n## %s\n", name) }

	line("## 상황\n")
	if strings.TrimSpace(in.Situation) == "" {
		line("(사람이 작성)")
	} else {
		b.WriteString(block(in.Situation))
	}

	section("실패")
	line("- TC: %s %s", span(in.Case.ID), span(in.Case.Title))
	source := span(in.Case.Source.Doc)
	if in.Case.Source.Section != "" {
		source += " " + span(in.Case.Source.Section)
	}
	line("- 출처 문서: %s", source)
	for _, r := range in.Result.Reasons {
		line("- 이유: %s", reason(r))
	}
	if f := in.Failure; f == nil {
		line("- 다시 실행한 판정: 분류하지 않아 알 수 없음")
		line("- 원인 후보: 분류하지 않음")
	} else {
		rerun := "다시 실행하지 않음"
		if f.Rerun != "" {
			rerun = span(string(f.Rerun))
		}
		line("- 다시 실행한 판정: %s", rerun)
		line("- 원인 후보: %s 「확정 전」", span(string(f.Candidate)))
	}

	section("단계")
	if len(in.Case.Steps) == 0 {
		line("(단계 없음)")
	}
	for i, s := range in.Case.Steps {
		line("%d. %s", i+1, span(s.Text))
	}

	section("서버 로그")
	logs := in.Result.LogLines
	switch {
	case len(logs) == 0:
		line("이 TC의 로그 줄이 없음")
	case len(logs) > maxLogLines:
		line("전체 %d줄 가운데 앞 %d줄\n", len(logs), maxLogLines)
		logs = logs[:maxLogLines]
	}
	if len(logs) > 0 {
		b.WriteString(block(strings.Join(logs, "\n")))
	}

	env := in.Selection.Environment
	dirty := ""
	if env.Dirty {
		dirty = " (커밋하지 않은 변경 있음)"
	}
	section("재현 환경")
	line("- 커밋: %s%s", orUnknown(env.Commit), dirty)
	line("- OS: %s", orUnknown(env.OS))
	line("- Node: %s", orUnknown(env.Node))
	line("- Playwright: %s", orUnknown(in.Playwright))
	line("- 실행 id: %s", span(in.Selection.RunID))

	section("재현 방법")
	commands := []string{"cd e2e", "npm ci --ignore-scripts", "npx playwright test tests/" + in.File}
	if env.Commit != "" {
		commands = append([]string{"git checkout " + env.Commit}, commands...)
	}
	b.WriteString(block(strings.Join(commands, "\n")))

	section("증거")
	line("- artifact: <%s>", in.EvidenceURL)
	names := make([]string, len(in.Files))
	for i, f := range in.Files {
		names[i] = span(f)
	}
	line("- 폴더 %s의 파일: %s", span(in.Case.ID+"/"), strings.Join(names, ", "))
	switch {
	case in.TraceURL != "":
		line("- trace: <https://trace.playwright.dev/?trace=%s>", url.QueryEscape(in.TraceURL))
	case slices.Contains(in.Files, "trace.zip"):
		line("- trace: artifact를 받아 푼 폴더에서 아래 명령\n")
		// 목록 항목의 본문은 두 칸 안쪽이라 코드 블록은 두 칸을 더 들인다.
		b.WriteString("  " + block("npx playwright show-trace "+in.Case.ID+"/trace.zip"))
	default:
		line("- trace: 파일이 없음")
	}

	section("담당 후보")
	owners := owner(in.Codeowners, "/e2e/tests/"+in.File)
	if len(owners) == 0 {
		line("정하지 못함")
	}
	for _, o := range owners {
		line("- %s", span(o))
	}
	return b.String()
}

func reason(r judge.Reason) string {
	s := span(r.Code)
	if r.Line > 0 {
		s += fmt.Sprintf(" (로그 %d번 줄)", r.Line)
	}
	if r.Detail != "" && slices.Contains(detailCodes, r.Code) {
		s += " " + span(r.Detail)
	}
	return s
}
