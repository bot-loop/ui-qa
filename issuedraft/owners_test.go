package issuedraft

import (
	"slices"
	"testing"
)

func TestOwner(t *testing.T) {
	const path = "/e2e/tests/order.spec.ts"
	for name, c := range map[string]struct {
		file string
		want []string
	}{
		"folder":        {"# 주석\n\n/e2e/tests/ @a\n/guard/ @b\n", []string{"a"}},
		"no_slash":      {"/e2e/tests @a\n", []string{"a"}},
		"file":          {"/e2e/tests/ @a\n/e2e/tests/order.spec.ts @b @o/t # 뒤 주석\n", []string{"b", "o/t"}},
		"last_wins":     {"/e2e/tests/order.spec.ts @b\n/e2e/ @a\n", []string{"a"}},
		"unowned":       {"/e2e/ @a\n/e2e/tests/\n", nil},
		"no_match":      {"/e2e/test/ @a\n/e2e/tests/order.spec @b\n", nil},
		"wildcard":      {"/e2e/tests/ @a\n/e2e/*.ts @b\n", nil},
		"relative":      {"/e2e/tests/ @a\ndocs/ @b\n", nil},
		"default_owner": {"* @a\n/e2e/tests/ @b\n", nil},
		"email_owner":   {"/e2e/tests/ @a someone@example.com\n", nil},
		"empty":         {"", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := owner([]byte(c.file), path); !slices.Equal(got, c.want) {
				t.Errorf("owner = %q, want %q", got, c.want)
			}
		})
	}
}
