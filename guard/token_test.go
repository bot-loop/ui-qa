package guard

import (
	"slices"
	"testing"
)

func TestScanSlash(t *testing.T) {
	for _, src := range []string{
		"const a = total / 2; // '",
		"const a = (x) / 2; const b = y[0]! / 2; const c = { n: 1 }.n / 2;",
		"if (x) /'/.test(x);",
		"function f() {}\n/'/.test(x);",
		"const r = [/'/, /[/*]/];\nreturn /\\/*'/;",
		"const s = `${a}/${b}` + `{` + '}';",
		"i++ / 2; n! / 2; x.of / 2; // '",
	} {
		if _, err := scan([]byte(src)); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestScanStatements(t *testing.T) {
	for src, want := range map[string]int{
		"const a = 1\nconst b = a\n":            2,
		"await page\n  .click()\n":              1,
		"if (x)\n  await a()\n":                 1,
		"return\nawait a()\n":                   2,
		"a = b &&\n  c\n":                       1,
		"if (x) {\n} else {\n}\nfoo()\n":        2,
		"for (let i = 0; i < 1; i++) {}\nb;\n":  2,
		"const o = {\n  a: 1,\n  b: 2,\n}\nc\n": 2,
	} {
		s, err := scan([]byte(src))
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if len(s.stmts) != want {
			t.Errorf("%q: 문장 %d개, want %d", src, len(s.stmts), want)
		}
	}
}

func TestScanRejects(t *testing.T) {
	for _, src := range []string{"a(", "a)", "a(]", "/* a", "`a", "a <!--b", "\x00", "sk\\u0069p()"} {
		if _, err := scan([]byte(src)); err == nil {
			t.Errorf("%q: 오류가 없음", src)
		}
	}
}

// '/'를 TypeScript와 다르게 읽으면 뒤의 z가 주석 안으로 숨는다. z가 보이거나 오류여야 한다.
func TestScanSlashHidesNothing(t *testing.T) {
	const regex, division = "/[/*]/.test('')\nz\n//*/", " / 2 + '/' + '/*'\nz\n//*/"
	for name, c := range map[string]struct {
		src    string
		reject bool // 어느 쪽인지 정하지 못해 거부해야 함
	}{
		"not_next_line":       {src: "a()\n!" + regex},
		"not_twice":           {src: "a()\n!!" + regex},
		"prefix_increment":    {src: "++" + regex},
		"prefix_decrement":    {src: "a = --" + regex},
		"increment_next_line": {src: "a()\n++" + regex},
		"member_for":          {src: "Symbol.for('a')" + division},
		"member_if":           {src: "a?.if()" + division},
		"declaration":         {src: "let a\n" + regex, reject: true},
		"import_from":         {src: "import a from 'b'\n" + regex, reject: true},
		"of_increment":        {src: "of++" + division, reject: true},
		"object_brace_not":    {src: "new {}!" + division, reject: true},
		"type_argument":       {src: "a as Array<number>" + division, reject: true},
		"of_name":             {src: "of" + division, reject: true},
		"of_name_not":         {src: "of!" + division, reject: true},
		"type_reserved":       {src: "a as void" + division, reject: true},
		"object_brace":        {src: "new {}" + division, reject: true},
	} {
		s, err := scan([]byte(c.src))
		if (err != nil) != c.reject {
			t.Errorf("%s: err = %v, reject %v", name, err, c.reject)
			continue
		}
		if err == nil && !slices.ContainsFunc(s.toks, func(k token) bool { return k.text == "z" }) {
			t.Errorf("%s: z가 숨음: %q", name, c.src)
		}
	}
}
