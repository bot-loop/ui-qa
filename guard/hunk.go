package guard

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tdewolff/parse/v2/js"
)

// hunk는 바뀐 줄의 반열린 구간이다. 줄 번호는 0부터 센다.
type hunk struct{ bs, be, hs, he int }

var hunkHeader = regexp.MustCompile(`(?m)^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func diffHunks(ctx context.Context, base, head []byte) (hunks []hunk, err error) {
	dir, err := os.MkdirTemp("", "assertguard-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	for name, content := range map[string][]byte{"base": base, "head": head} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return nil, err
		}
	}
	cmd := gitCommand(ctx, dir, "diff", "--no-index", "-U0", "--text", "--no-ext-diff", "--no-textconv", "--no-color", "base", "head")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("git diff: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	for _, m := range hunkHeader.FindAllStringSubmatch(stdout.String(), -1) {
		var n [4]int
		for i, v := range m[1:] {
			if n[i], err = strconv.Atoi(cmp.Or(v, "1")); err != nil {
				return nil, err
			}
		}
		// 줄 수가 0이면 시작 번호는 끼워 넣는 자리의 앞 줄이다.
		h := hunk{bs: n[0], hs: n[2]}
		if n[1] > 0 {
			h.bs--
		}
		if n[3] > 0 {
			h.hs--
		}
		h.be, h.he = h.bs+n[1], h.hs+n[3]
		hunks = append(hunks, h)
	}
	if len(hunks) == 0 && !bytes.Equal(base, head) {
		return nil, errors.New("git diff 결과에서 hunk를 찾지 못함")
	}
	return hunks, nil
}

// widen은 글자는 같지만 토큰이 달라진 줄(주석이나 문자열 안팎으로 옮겨짐)을 hunk에 넣고 붙은 hunk를 합친다.
func widen(base, head *source, hunks []hunk) []hunk {
	out := slices.Clone(hunks)
	b, h := 0, 0
	for _, next := range append(slices.Clone(hunks), hunk{bs: len(base.lines), hs: len(head.lines)}) {
		for ; b < next.bs && h < next.hs; b, h = b+1, h+1 {
			if !slices.Equal(base.lineSig(b), head.lineSig(h)) {
				out = append(out, hunk{b, b + 1, h, h + 1})
			}
		}
		b, h = next.be, next.he
	}
	slices.SortFunc(out, func(x, y hunk) int { return cmp.Or(cmp.Compare(x.bs, y.bs), cmp.Compare(x.hs, y.hs)) })
	var merged []hunk
	for _, x := range out {
		if n := len(merged); n > 0 && x.bs <= merged[n-1].be && x.hs <= merged[n-1].he {
			merged[n-1].be, merged[n-1].he = max(merged[n-1].be, x.be), max(merged[n-1].he, x.he)
			continue
		}
		merged = append(merged, x)
	}
	return merged
}

// lineRange는 [first, last] 줄의 닫힌 구간이다.
type lineRange struct{ first, last int }

func (s *source) linesOf(sp span) lineRange {
	return lineRange{s.toks[sp.first].line, s.toks[sp.last].end}
}

// touched는 [from, to) 줄 가운데 r에 속하면서 토큰이 있는 줄이 있는지 본다.
func (s *source) touched(r lineRange, from, to int) bool {
	for l := max(r.first, from); l <= r.last && l < to; l++ {
		if len(s.at[l]) > 0 {
			return true
		}
	}
	return false
}

// insertedInto는 새 줄이 기존 줄을 함께 가진 구간 r 안에 들어갔는지 본다.
func (s *source) insertedInto(r lineRange, from, to int) bool {
	return s.touched(r, from, to) && (s.touched(r, 0, from) || s.touched(r, to, len(s.lines)))
}

// assertions는 'expect(' 나 'expect.'가 든 문장이다.
func (s *source) assertions() []span {
	var out []span
	for i, t := range s.toks {
		if t.text != "expect" {
			continue
		}
		switch {
		case s.is(i+1, js.OpenParenToken), s.is(i+1, js.DotToken), s.is(i+1, js.OptChainToken),
			s.is(i+1, js.OpenBracketToken), s.is(i+1, js.LtToken):
			out = append(out, s.stmts[t.stmt])
		}
	}
	return out
}

type declaration struct {
	names []string
	at    span
}

// declarations는 이름을 선언하거나 대입하는 자리다.
func (s *source) declarations() []declaration {
	var out []declaration
	for i, t := range s.toks {
		stmt := s.stmts[t.stmt]
		switch {
		case (t.tt == js.ConstToken || t.tt == js.LetToken || t.tt == js.VarToken) &&
			(s.is(i+1, js.OpenBraceToken) || s.is(i+1, js.OpenBracketToken) || (i+1 < len(s.toks) && js.IsIdentifier(s.toks[i+1].tt))):
			d := declaration{at: span{i, stmt.last}}
			pattern, depth := true, 0
			for j := i + 1; j <= stmt.last; j++ {
				tt := s.toks[j].tt
				if _, ok := closes[tt]; ok {
					depth--
				}
				if depth < 0 { // for 조건 안의 선언은 조건까지만 본다
					d.at.last = j
					break
				}
				switch {
				case depth == 0 && (tt == js.EqToken || tt == js.ColonToken || tt == js.OfToken || tt == js.InToken):
					pattern = false
				case depth == 0 && tt == js.CommaToken:
					pattern = true
				case pattern && js.IsIdentifier(tt):
					d.names = append(d.names, s.toks[j].text)
				}
				if isOpen(tt) {
					depth++
				}
			}
			out = append(out, d)
		case (t.tt == js.FunctionToken || t.tt == js.ClassToken) && i+1 < len(s.toks) && js.IsIdentifier(s.toks[i+1].tt):
			out = append(out, declaration{[]string{s.toks[i+1].text}, span{i, stmt.last}})
		case stmt.first == i && js.IsIdentifier(t.tt) && i+1 < len(s.toks) && isAssign(s.toks[i+1].tt):
			out = append(out, declaration{[]string{t.text}, stmt})
		}
	}
	return out
}

func isAssign(tt js.TokenType) bool {
	switch tt {
	case js.EqToken, js.AddEqToken, js.SubEqToken, js.MulEqToken, js.DivEqToken, js.ModEqToken, js.ExpEqToken,
		js.AndEqToken, js.OrEqToken, js.NullishEqToken:
		return true
	}
	return false
}

func (s *source) identifiers(sp span, into map[string]bool) {
	for i := sp.first; i <= sp.last; i++ {
		if js.IsIdentifier(s.toks[i].tt) {
			into[s.toks[i].text] = true
		}
	}
}

// verificationNames는 단언 문장에 나온 이름과 그 이름을 만드는 데 쓴 이름이다.
func verificationNames(sources ...*source) map[string]bool {
	names := map[string]bool{}
	for _, s := range sources {
		for _, a := range s.assertions() {
			s.identifiers(a, names)
		}
	}
	for before := -1; before != len(names); {
		before = len(names)
		for _, s := range sources {
			for _, d := range s.declarations() {
				if slices.ContainsFunc(d.names, func(n string) bool { return names[n] }) {
					s.identifiers(d.at, names)
				}
			}
		}
	}
	return names
}

type binding struct {
	at       lineRange
	fixtures bool // e2e/tests/fixtures에서 이름 그대로 가져오는 import
}

// bindings는 expect나 test라는 이름을 만들거나 값으로 넘기는 자리다. name은 저장소 기준 파일 경로다.
func (s *source) bindings(name string) []binding {
	var out []binding
	for i, t := range s.toks {
		if s.bindsString(i) {
			out = append(out, binding{at: lineRange{t.line, t.end}})
			continue
		}
		if (t.text != "expect" && t.text != "test") || s.is(i-1, js.DotToken) || s.is(i-1, js.OptChainToken) {
			continue
		}
		stmt := s.stmts[t.stmt]
		imported := s.toks[stmt.first].tt == js.ImportToken
		declared := s.is(i-1, js.FunctionToken) || s.is(i-1, js.ClassToken)
		called := s.is(i+1, js.OpenParenToken) || s.is(i+1, js.DotToken) || s.is(i+1, js.OptChainToken) || s.is(i+1, js.OpenBracketToken) || s.is(i+1, js.LtToken)
		switch {
		case imported:
			out = append(out, binding{s.linesOf(stmt), s.importsFixtures(name, stmt)})
		case declared || !called:
			out = append(out, binding{at: lineRange{t.line, t.end}})
		}
	}
	return out
}

// bindsString은 i가 import·export에서 expect나 test를 가리키는 문자열 이름인지 본다.
// 'exp\x65ct'처럼 이스케이프가 든 이름은 풀지 않고 그대로 걸린 것으로 본다.
func (s *source) bindsString(i int) bool {
	if !s.is(i, js.StringToken) || !s.moduleName(i) {
		return false
	}
	name := s.text(i)[1 : len(s.text(i))-1]
	return name == "expect" || name == "test" || strings.Contains(name, `\`)
}

// moduleName은 i가 'import { ... }', 'export { ... }'의 항목이거나 'export * as' 뒤의 이름인지 본다.
func (s *source) moduleName(i int) bool {
	if s.is(i-1, js.AsToken) && s.is(i-2, js.MulToken) {
		return true
	}
	open := i - 1
	for ; open >= 0 && !isOpen(s.toks[open].tt); open-- {
		if m := s.toks[open].match; m >= 0 {
			open = m
		}
	}
	if !s.is(open, js.OpenBraceToken) {
		return false
	}
	if s.is(open-1, js.CommaToken) { // 'import base, { ... }'
		return s.is(s.stmts[s.toks[open].stmt].first, js.ImportToken)
	}
	return s.is(open-1, js.ImportToken) || s.is(open-1, js.ExportToken)
}

var fixturesPath = regexp.MustCompile(`^['"]((\./|(\.\./)+)fixtures)['"]$`)

// importsFixtures는 이름을 바꾸지 않고 e2e/tests/fixtures에서 가져오는 import인지 본다.
func (s *source) importsFixtures(name string, stmt span) bool {
	i := stmt.first + 1
	if !s.is(i, js.OpenBraceToken) {
		return false
	}
	end := s.toks[i].match
	for j := i + 1; j < end; j++ {
		if s.is(j, js.AsToken) {
			return false
		}
	}
	from := fixturesPath.FindStringSubmatch(s.text(end + 2))
	return s.is(end+1, js.FromToken) && from != nil && path.Join(path.Dir(name), from[1]) == testsDir+"fixtures"
}

var disabling = map[string]bool{"skip": true, "fixme": true, "only": true, "fail": true}

// member는 i가 'x[...]'의 문자열이면 따옴표를 뺀 이름을 돌려준다.
func (s *source) member(i int) string {
	t := s.toks[i]
	if (t.tt != js.StringToken && t.tt != js.TemplateToken) || !s.is(i-1, js.OpenBracketToken) || !s.is(i+1, js.CloseBracketToken) {
		return ""
	}
	return t.text[1 : len(t.text)-1]
}

func (s *source) disables(i int) bool {
	if js.IsIdentifier(s.toks[i].tt) && disabling[s.text(i)] {
		return true
	}
	m := s.member(i)
	return disabling[m] || strings.Contains(m, `\x`) || strings.Contains(m, `\u`)
}

// softens는 i가 'expect.soft', 'expect.configure'의 이름 자리인지 본다.
func (s *source) softens(i int) bool {
	name, object := s.text(i), i-2
	if s.member(i) != "" {
		name = s.member(i)
	} else if !s.is(i-1, js.DotToken) && !s.is(i-1, js.OptChainToken) {
		return false
	}
	return (name == "soft" || name == "configure") && s.text(object) == "expect"
}

var locatorCalls = map[string]bool{
	"locator": true, "getByRole": true, "getByText": true, "getByLabel": true, "getByPlaceholder": true,
	"getByAltText": true, "getByTitle": true, "getByTestId": true, "frameLocator": true, "contentFrame": true,
	"filter": true, "first": true, "last": true, "nth": true, "and": true, "or": true,
}

var actions = map[string]bool{
	"click": true, "dblclick": true, "fill": true, "clear": true, "press": true, "pressSequentially": true,
	"check": true, "uncheck": true, "setChecked": true, "selectOption": true, "hover": true, "tap": true,
	"focus": true, "blur": true, "setInputFiles": true, "scrollIntoViewIfNeeded": true,
}

// locatorEnd는 idx[n]에서 시작하는 '.로케이터(...)' 하나의 다음 위치를 돌려준다. 아니면 n이다.
func (s *source) locatorEnd(idx []int, n int) int {
	text := func(k int) string {
		if k < len(idx) {
			return s.text(idx[k])
		}
		return ""
	}
	if text(n) != "." || !locatorCalls[text(n+1)] {
		return n
	}
	if text(n+1) == "contentFrame" && text(n+2) != "(" {
		return n + 2
	}
	if text(n+2) != "(" {
		return n
	}
	k := n + 3
	for k < len(idx) && text(k) != ")" {
		next := s.literalEnd(idx, k)
		if next == k {
			return n
		}
		k = next
		if text(k) == "," {
			k++
		} else if text(k) != ")" {
			return n
		}
	}
	if text(k) != ")" {
		return n
	}
	return k + 1
}

// literalEnd는 실행되는 코드가 없는 인자 값 하나의 다음 위치를 돌려준다. 아니면 n이다.
func (s *source) literalEnd(idx []int, n int) int {
	if n >= len(idx) {
		return n
	}
	t := s.toks[idx[n]]
	switch {
	case t.tt == js.StringToken || t.tt == js.TemplateToken || t.tt == js.RegExpToken ||
		t.tt == js.TrueToken || t.tt == js.FalseToken || js.IsNumeric(t.tt):
		return n + 1
	case t.tt == js.SubToken && n+1 < len(idx) && js.IsNumeric(s.toks[idx[n+1]].tt):
		return n + 2
	case t.text == "page": // 'page.'로 시작하는 로케이터
		k := n + 1
		for next := s.locatorEnd(idx, k); next != k; next = s.locatorEnd(idx, k) {
			k = next
		}
		if k == n+1 {
			return n
		}
		return k
	case t.tt == js.OpenBracketToken || t.tt == js.OpenBraceToken:
		object := t.tt == js.OpenBraceToken
		k := n + 1
		for k < len(idx) {
			if _, ok := closes[s.toks[idx[k]].tt]; ok {
				return k + 1
			}
			if object {
				key := s.toks[idx[k]]
				if (!js.IsIdentifierName(key.tt) && key.tt != js.StringToken) || k+1 >= len(idx) || s.text(idx[k+1]) != ":" {
					return n
				}
				k += 2
			}
			next := s.literalEnd(idx, k)
			if next == k {
				return n
			}
			k = next
			if k < len(idx) && s.text(idx[k]) == "," {
				k++
			}
		}
	}
	return n
}

const placeholder = "⟨locator⟩"

// normalize는 로케이터 호출 사슬을 자리표시 하나로 바꾼 토큰열이다.
func (s *source) normalize(idx []int) []string {
	var out []string
	for n := 0; n < len(idx); {
		if next := s.locatorEnd(idx, n); next != n {
			if len(out) == 0 || out[len(out)-1] != placeholder {
				out = append(out, placeholder)
			}
			n = next
			continue
		}
		out = append(out, s.text(idx[n]))
		n++
	}
	return out
}

// statementsOn은 토큰 idx가 속한 문장을 순서대로, 각 문장의 자기 토큰으로 돌려준다.
func (s *source) statementsOn(idx []int) [][]int {
	var out [][]int
	seen := map[int]bool{}
	for _, i := range idx {
		id := s.toks[i].stmt
		if seen[id] {
			continue
		}
		seen[id] = true
		var own []int
		for j := s.stmts[id].first; j <= s.stmts[id].last; j++ {
			if s.toks[j].stmt == id {
				own = append(own, j)
			}
		}
		out = append(out, own)
	}
	return out
}

// isAction은 선택자가 검증에 닿지 않는 행동 문장인지 본다. 입력은 normalize한 토큰열이다.
func isAction(n []string, verify map[string]bool) bool {
	if len(n) > 0 && n[len(n)-1] == ";" {
		n = n[:len(n)-1]
	}
	if len(n) == 5 && n[0] == "const" && n[2] == "=" && n[4] == placeholder {
		return !verify[n[1]]
	}
	if len(n) < 7 || n[0] != "await" || n[2] != placeholder || n[3] != "." || !actions[n[4]] || n[5] != "(" {
		return false
	}
	// 행동 호출의 ')'가 문장의 끝이어야 한다. 뒤에 '.catch(...)'가 붙으면 행동 문장이 아니다.
	depth := 0
	for i := 5; i < len(n); i++ {
		switch n[i] {
		case "(":
			depth++
		case ")":
			if depth--; depth == 0 {
				return i == len(n)-1
			}
		}
	}
	return false
}

// compare는 테스트 파일 하나의 앞뒤를 hunk마다 검사한다. added는 새 파일이다.
func compare(ctx context.Context, name string, before, after []byte, added bool, report *Report) error {
	base, baseErr := scan(before)
	head, headErr := scan(after)
	if baseErr != nil || headErr != nil {
		report.Violations = append(report.Violations, Finding{Code: codeUnreadable, Path: name, Line: 1})
		return nil
	}
	hunks, err := diffHunks(ctx, before, after)
	if err != nil {
		return fmt.Errorf("%q: %w", name, err)
	}
	verify := verificationNames(base, head)
	baseAsserts, headAsserts := base.assertions(), head.assertions()
	baseDecls, headDecls := base.declarations(), head.declarations()
	baseBinds, headBinds := base.bindings(name), head.bindings(name)
	verifies := func(d declaration) bool {
		return slices.ContainsFunc(d.names, func(n string) bool { return verify[n] })
	}
	for _, h := range widen(base, head, hunks) {
		bt, ht := base.tokensIn(h.bs, h.be), head.tokensIn(h.hs, h.he)
		if slices.Equal(base.sig(bt), head.sig(ht)) {
			continue
		}
		finding := Finding{
			Path: name, Line: h.hs + 1,
			Before: strings.Join(base.lines[h.bs:h.be], "\n"),
			After:  strings.Join(head.lines[h.hs:h.he], "\n"),
		}
		if h.hs == h.he {
			finding.Line = h.bs + 1
		}
		var codes []string
		violate := func(code string, found bool) {
			if found {
				codes = append(codes, code)
			}
		}
		violate(codeAssertionChanged,
			slices.ContainsFunc(baseAsserts, func(a span) bool { return base.touched(base.linesOf(a), h.bs, h.be) }) ||
				slices.ContainsFunc(headAsserts, func(a span) bool { return head.insertedInto(head.linesOf(a), h.hs, h.he) }))
		violate(codeSoftAssertion, slices.ContainsFunc(ht, head.softens))
		violate(codeDisabledTest, slices.ContainsFunc(ht, head.disables))
		violate(codeExpectBinding,
			slices.ContainsFunc(baseBinds, func(b binding) bool { return base.touched(b.at, h.bs, h.be) }) ||
				slices.ContainsFunc(headBinds, func(b binding) bool {
					return head.touched(b.at, h.hs, h.he) && (!added || !b.fixtures)
				}))
		verifyDecl := slices.ContainsFunc(baseDecls, func(d declaration) bool {
			return verifies(d) && base.touched(base.linesOf(d.at), h.bs, h.be)
		}) || slices.ContainsFunc(headDecls, func(d declaration) bool {
			return verifies(d) && head.insertedInto(head.linesOf(d.at), h.hs, h.he)
		})
		violate(codeAssertionSelector, verifyDecl)

		allowed := ""
		if len(codes) == 0 {
			baseStmts, headStmts := base.statementsOn(bt), head.statementsOn(ht)
			switch {
			case slices.EqualFunc(baseStmts, headStmts, func(x, y []int) bool {
				return slices.Equal(base.normalize(x), head.normalize(y))
			}):
				allowed = codeActionSelector
				for _, stmt := range headStmts {
					violate(codeAssertionSelector, !isAction(head.normalize(stmt), verify) && len(codes) == 0)
				}
			case len(bt) == 0:
				allowed = codeAdded
			default:
				allowed = codeOther
			}
		}
		for _, code := range codes {
			finding.Code = code
			report.Violations = append(report.Violations, finding)
		}
		if len(codes) > 0 {
			continue
		}
		finding.Code = allowed
		if allowed == codeActionSelector {
			report.Selectors = append(report.Selectors, finding)
		} else {
			report.Review = append(report.Review, finding)
		}
	}
	return nil
}
