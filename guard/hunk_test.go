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
