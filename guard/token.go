package guard

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

// token은 공백과 주석을 뺀 어휘 하나다. 줄 번호는 0부터 세고 git처럼 '\n'으로만 나눈다.
type token struct {
	tt        js.TokenType
	text      string
	line, end int
	nl        bool // 앞 토큰과 사이에 줄바꿈이 있음
	match     int  // 짝이 되는 괄호의 위치. 괄호가 아니면 -1
	block     bool // 객체 리터럴이 아닌 블록의 '{'
	stmt      int  // 가장 안쪽 블록에서 이 토큰이 속한 문장
}

// span은 토큰 위치의 닫힌 구간이다.
type span struct{ first, last int }

type source struct {
	lines []string
	toks  []token
	stmts []span  // 첫 토큰과 끝 토큰. 안쪽 블록의 토큰도 구간에 들어간다
	at    [][]int // 줄 → 그 줄에 걸친 토큰
}

func splitLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func isOpen(tt js.TokenType) bool {
	return tt == js.OpenParenToken || tt == js.OpenBracketToken || tt == js.OpenBraceToken
}

var closes = map[js.TokenType]js.TokenType{
	js.CloseParenToken:   js.OpenParenToken,
	js.CloseBracketToken: js.OpenBracketToken,
	js.CloseBraceToken:   js.OpenBraceToken,
}

// scan은 내용을 토큰으로 나누고 괄호 짝과 문장을 정한다. 나누지 못하면 오류다.
func scan(content []byte) (*source, error) {
	s := &source{lines: splitLines(content)}
	s.at = make([][]int, len(s.lines))
	// lexer가 입력 뒤에 바이트를 덧붙이므로 사본을 넘긴다.
	lexer := js.NewLexer(parse.NewInputBytes(slices.Clone(content)))
	var open []int
	line, offset, nl := 0, 0, false
	for {
		tt, data := lexer.Next()
		if tt == js.DivToken || tt == js.DivEqToken {
			regex, ok := s.regexNext(nl)
			if !ok {
				return nil, fmt.Errorf("%d번째 줄의 '/'가 나눗셈인지 정규식인지 정하지 못함", line+1)
			}
			if regex {
				tt, data = lexer.RegExp()
			}
		}
		if tt == js.ErrorToken {
			if errors.Is(lexer.Err(), io.EOF) && offset == len(content) {
				break
			}
			return nil, fmt.Errorf("%d번째 줄을 토큰으로 나누지 못함: %v", line+1, lexer.Err())
		}
		offset += len(data)
		text := string(data)
		newlines := strings.Count(text, "\n")
		switch tt {
		case js.WhitespaceToken:
		case js.LineTerminatorToken, js.CommentLineTerminatorToken:
			nl = true
		case js.CommentToken:
			// TypeScript는 '<!--'와 '-->'를 주석이 아니라 연산자로 읽는다.
			if !strings.HasPrefix(text, "/") {
				return nil, fmt.Errorf("%d번째 줄에 HTML 주석 표기가 있음", line+1)
			}
		default:
			// '\u0073kip'처럼 이스케이프로 쓴 이름은 규칙이 알아보지 못한다.
			if js.IsIdentifierName(tt) && strings.Contains(text, `\`) {
				return nil, fmt.Errorf("%d번째 줄의 식별자에 이스케이프가 있음", line+1)
			}
			i := len(s.toks)
			t := token{tt: tt, text: text, line: line, end: line + newlines, nl: nl, match: -1}
			nl = false
			if tt == js.OpenBraceToken {
				t.block = s.opensBlock(open)
			}
			if isOpen(tt) {
				open = append(open, i)
			} else if want, ok := closes[tt]; ok {
				if len(open) == 0 || s.toks[open[len(open)-1]].tt != want {
					return nil, fmt.Errorf("%d번째 줄의 괄호 짝이 맞지 않음", line+1)
				}
				t.match = open[len(open)-1]
				s.toks[t.match].match = i
				open = open[:len(open)-1]
			}
			s.toks = append(s.toks, t)
			for l := t.line; l <= t.end && l < len(s.at); l++ {
				s.at[l] = append(s.at[l], i)
			}
		}
		line += newlines
	}
	if len(open) != 0 {
		return nil, errors.New("닫히지 않은 괄호가 있음")
	}
	s.split()
	return s, nil
}

func (s *source) is(i int, tt js.TokenType) bool {
	return i >= 0 && i < len(s.toks) && s.toks[i].tt == tt
}

func (s *source) text(i int) string {
	if i < 0 || i >= len(s.toks) {
		return ""
	}
	return s.toks[i].text
}

func (s *source) afterDot(i int) bool {
	return s.is(i-1, js.DotToken) || s.is(i-1, js.OptChainToken)
}

// controlHeader는 i의 ')'가 if·for·while의 조건을 닫는지 본다. 'a.for()' 같은 호출은 아니다.
func (s *source) controlHeader(i int) bool {
	j := s.toks[i].match - 1
	if s.is(j, js.AwaitToken) {
		j--
	}
	return !s.afterDot(j) &&
		(s.is(j, js.IfToken) || s.is(j, js.ForToken) || s.is(j, js.WhileToken) || s.is(j, js.WithToken))
}

// regexNext는 지금 읽는 '/'가 정규식의 시작인지 정한다. nl은 앞 토큰과 사이의 줄바꿈이다.
// TypeScript와 다르게 읽으면 뒤의 코드가 주석이나 문자열 안으로 숨으므로, 앞 토큰만으로
// 정하지 못하는 자리는 ok가 거짓이다.
func (s *source) regexNext(nl bool) (regex, ok bool) {
	i := len(s.toks) - 1
	j := i
	for s.is(j, js.NotToken) || s.is(j, js.IncrToken) || s.is(j, js.DecrToken) {
		j--
	}
	// '>'는 비교 연산자일 수도, 타입 인자의 끝일 수도 있다. 'of'는 for-of의 것일 수도 이름일 수도 있다.
	if s.is(j, js.GtToken) || s.is(j, js.GtGtToken) || s.is(j, js.GtGtGtToken) || (s.is(j, js.OfToken) && !s.afterDot(j)) {
		return false, false
	}
	// 'x as void / 2'의 타입 이름과, 객체인지 블록인지 앞 토큰으로만 정한 '}'도 같다.
	if (s.is(j-1, js.AsToken) && !s.valueEnds(j)) || (s.is(j, js.CloseBraceToken) && !nl) {
		return false, false
	}
	if !s.valueEnds(i) {
		return true, true
	}
	// 줄 첫머리의 '/'는 'let a'나 import 문 뒤에서 새 문장의 정규식이 된다.
	return false, !nl
}

// valueEnds는 i의 토큰이 값으로 끝나는지 본다. 뒤의 '/'는 값 뒤에서만 나눗셈이다.
func (s *source) valueEnds(i int) bool {
	if i < 0 {
		return false
	}
	t := s.toks[i]
	if js.IsIdentifierName(t.tt) && s.afterDot(i) {
		return true
	}
	switch t.tt {
	case js.StringToken, js.TemplateToken, js.TemplateEndToken, js.RegExpToken, js.PrivateIdentifierToken,
		js.CloseBracketToken, js.ThisToken, js.SuperToken, js.TrueToken, js.FalseToken, js.NullToken:
		return true
	case js.CloseParenToken:
		return !s.controlHeader(i)
	case js.CloseBraceToken:
		return !s.toks[t.match].block
	case js.NotToken, js.IncrToken, js.DecrToken:
		// 'a!', 'a++'처럼 같은 줄에서 값 뒤에 붙을 때만 값이 끝난다. 그 밖은 뒤에 피연산자가 온다.
		return !t.nl && s.valueEnds(i-1)
	case js.OfToken:
		return false
	}
	return js.IsNumeric(t.tt) || js.IsIdentifier(t.tt)
}

// opensBlock은 지금 읽는 '{'가 객체 리터럴이 아니라 블록인지 앞 토큰으로 정한다.
func (s *source) opensBlock(open []int) bool {
	i := len(s.toks) - 1
	if i < 0 {
		return true
	}
	switch tt := s.toks[i].tt; tt {
	case js.ArrowToken, js.GtToken, js.GtGtToken:
		return true
	case js.ColonToken: // 'case x: {'는 블록, '{ a: {'는 객체
		return len(open) == 0 || s.toks[open[len(open)-1]].block
	case js.OpenParenToken, js.OpenBracketToken, js.CommaToken, js.EllipsisToken, js.QuestionToken,
		js.ReturnToken, js.AwaitToken, js.YieldToken, js.ConstToken, js.LetToken, js.VarToken,
		js.ImportToken, js.ExportToken, js.AsToken:
		return false
	default:
		return !js.IsOperator(tt)
	}
}

// startsNewStatement는 세미콜론 없이 줄바꿈으로 문장이 끝나는 자리인지 본다.
func (s *source) startsNewStatement(i int) bool {
	t := s.toks[i]
	if !t.nl {
		return false
	}
	prev := s.toks[i-1].tt
	if !s.valueEnds(i-1) && prev != js.ReturnToken && prev != js.BreakToken && prev != js.ContinueToken &&
		(prev != js.CloseBraceToken || !s.toks[s.toks[i-1].match].block) {
		return false
	}
	switch t.tt {
	case js.DotToken, js.OptChainToken, js.OpenParenToken, js.OpenBracketToken, js.OpenBraceToken,
		js.CommaToken, js.CloseParenToken, js.CloseBracketToken, js.QuestionToken, js.ColonToken, js.ArrowToken,
		js.TemplateMiddleToken, js.TemplateEndToken, js.AsToken, js.InToken, js.InstanceofToken,
		js.ElseToken, js.CatchToken, js.FinallyToken:
		return false
	case js.NotToken, js.BitNotToken, js.IncrToken, js.DecrToken:
		return true
	}
	return !js.IsOperator(t.tt)
}

// split은 블록마다 문장을 나눈다. 블록의 '{'와 '}'는 바깥 문장에 속한다.
func (s *source) split() {
	type frame struct{ stmt, depth int }
	frames := []frame{{stmt: -1}}
	for i := range s.toks {
		t := &s.toks[i]
		closing := t.match >= 0 && t.match < i
		var opener token
		if closing {
			opener = s.toks[t.match]
		}
		if closing && opener.block {
			frames = frames[:len(frames)-1]
		}
		f := &frames[len(frames)-1]
		if closing && !opener.block {
			f.depth--
		}
		if f.stmt < 0 || (f.depth == 0 && !closing && s.startsNewStatement(i)) {
			f.stmt = len(s.stmts)
			s.stmts = append(s.stmts, span{i, i})
		}
		t.stmt = f.stmt
		s.stmts[t.stmt].last = i
		switch {
		case isOpen(t.tt) && t.block:
			frames = append(frames, frame{stmt: -1})
		case isOpen(t.tt):
			f.depth++
		case t.tt == js.SemicolonToken && f.depth == 0:
			f.stmt = -1
		}
	}
}

// sig는 토큰열의 비교용 표현이다.
func (s *source) sig(idx []int) []string {
	out := make([]string, len(idx))
	for n, i := range idx {
		out[n] = fmt.Sprintf("%d %s", s.toks[i].tt, s.toks[i].text)
	}
	return out
}

// lineSig는 한 줄의 토큰이다. 여러 줄 토큰은 몇 번째 줄인지까지 비교한다.
func (s *source) lineSig(line int) []string {
	out := s.sig(s.at[line])
	for n, i := range s.at[line] {
		out[n] = fmt.Sprintf("%d %s", line-s.toks[i].line, out[n])
	}
	return out
}

// tokensIn은 [from, to) 줄에 걸친 토큰을 순서대로 돌려준다.
func (s *source) tokensIn(from, to int) []int {
	var out []int
	for l := from; l < to; l++ {
		for _, i := range s.at[l] {
			if len(out) == 0 || out[len(out)-1] < i {
				out = append(out, i)
			}
		}
	}
	return out
}
