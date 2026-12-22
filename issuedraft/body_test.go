package issuedraft

import "testing"

func TestSpan(t *testing.T) {
	for in, want := range map[string]string{
		"a":    "`a`",
		"":     "`  `",
		"a`b":  "``a`b``",
		"`a":   "`` `a ``",
		"a\nb": "`a b`",
		"``x`": "``` ``x` ```",
	} {
		if got := span(in); got != want {
			t.Errorf("span(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBlock(t *testing.T) {
	if got, want := block("a\r\nb\rc\n"), "    a\n    b\n    c\n"; got != want {
		t.Errorf("block = %q", got)
	}
}
