package guard

import (
	"slices"
	"testing"
)

func TestDiffHunks(t *testing.T) {
	for _, c := range []struct {
		base, head string
		want       []hunk
	}{
		{"a\nb\n", "a\nx\nb\n", []hunk{{1, 1, 1, 2}}},
		{"a\nb\n", "b\n", []hunk{{0, 1, 0, 0}}},
		{"a\n", "b\n", []hunk{{0, 1, 0, 1}}},
		{"a\n", "a\n", nil},
	} {
		got, err := diffHunks(t.Context(), []byte(c.base), []byte(c.head))
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q -> %q: %v, %v, want %v", c.base, c.head, got, err, c.want)
		}
	}
}

func TestActionStatement(t *testing.T) {
	for src, want := range map[string]bool{
		"await page.locator('a').click();":                                      true,
		"await page.locator('a', { has: page.locator('b') }).nth(-1).fill('x')": true,
		"const add = page.getByTestId('add');":                                  true,
		"const total = page.getByTestId('t');":                                  false,
		"await page.locator('a').waitFor();":                                    false,
		"await page.locator('a').click().catch(() => {});":                      false,
		"await page.locator(build()).click();":                                  false,
		"await page.locator('a' + b).click();":                                  false,
		"await page.locator('a', { hasText: name }).click();":                   false,
		"await page.locator(`a${b}`).click();":                                  false,
		"page.locator('a').click();":                                            false,
	} {
		s, err := scan([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		all := s.tokensIn(0, len(s.lines))
		stmts := s.statementsOn(all)
		if got := isAction(s.normalize(stmts[0]), map[string]bool{"total": true}); got != want {
			t.Errorf("%q: %v, want %v", src, got, want)
		}
	}
}

func TestBindsString(t *testing.T) {
	for src, want := range map[string]bool{
		`export { noop as 'expect' };`:                   true,
		`export { a, noop as "test" };`:                  true,
		`export { noop as 'exp\x65ct' };`:                true,
		`export { noop as 't\u0065st' };`:                true,
		`export { 'expect' } from './fake';`:             true,
		`export * as 'expect' from './fake';`:            true,
		`import { 'test' as t } from './fixtures';`:      true,
		`import base, { 'test' as t } from './a';`:       true,
		`export { noop as 'total' };`:                    false,
		`export const words = ['a', 'test'];`:            false,
		`export const o = { a: { b: 1 }, c: 'expect' };`: false,
		`call(a, { 'test': 1 });`:                        false,
		`const kind = value as 'test';`:                  false,
		`import a from 'test';`:                          false,
		`import { a } from 'test';`:                      false,
		`await import('test');`:                          false,
	} {
		s, err := scan([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		got := false
		for i := range s.toks {
			got = got || s.bindsString(i)
		}
		if got != want {
			t.Errorf("%s: %v, want %v", src, got, want)
		}
	}
}

func TestImportsFixtures(t *testing.T) {
	for _, c := range []struct {
		name, names, from string
		want              bool
	}{
		{"e2e/tests/a.spec.ts", "expect", "./fixtures", true},
		{"e2e/tests/cart/a.spec.ts", "expect", "../fixtures", true},
		{"e2e/tests/a.spec.ts", "expect", "../fixtures", false},
		{"e2e/tests/cart/a.spec.ts", "expect", "./fixtures", false},
		{"e2e/tests/a.spec.ts", "expect", "fixtures", false}, // 상대 경로가 아니면 패키지 이름이다
		{"e2e/tests/a.spec.ts", "expect, test", "./fixtures", true},
		{"e2e/tests/a.spec.ts", "noop as expect", "./fixtures", false},
		{"e2e/tests/a.spec.ts", "test, noop as expect", "./fixtures", false},
		{"e2e/tests/a.spec.ts", "expect as check, test", "./fixtures", false},
	} {
		s, err := scan([]byte("import { " + c.names + " } from '" + c.from + "';"))
		if err != nil {
			t.Fatal(err)
		}
		if got := s.importsFixtures(c.name, s.stmts[0]); got != c.want {
			t.Errorf("%s의 { %s } from %q: %v, want %v", c.name, c.names, c.from, got, c.want)
		}
	}
}
