package guard

import "testing"

func TestScanSlash(t *testing.T) {
	for _, src := range []string{
		"const a = total / 2; // '",
		"const a = (x) / 2; const b = y[0]! / 2; const c = { n: 1 }.n / 2;",
		"if (x) /'/.test(x);",
		"function f() {}\n/'/.test(x);",
		"const r = [/'/, /[/*]/];\nreturn /\\/*'/;",
		"const s = `${a}/${b}` + `{` + '}';",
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
