package main

import (
	"strings"
	"testing"
)

const caseYAML = `version: 1
id: demo-order
title: 주문한다
audience: agent
status: draft
source: {doc: specs/shop.md}
steps:
  - text: 담는다
expect: e2e/expect/demo-order.yaml
`

const expectYAML = `version: 1
tc: demo-order
ordered: false
events:
  - {method: POST, path: /api/cart, status: 201, event: cart.item_added}
`

// caseRepo는 TC 하나와 출처 문서가 있는 폴더로 옮긴다.
func caseRepo(t *testing.T, tc string) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeFile(t, "specs/shop.md", "# 상점\n")
	writeFile(t, "tc/demo-order.yaml", tc)
}

func TestTCLintCommand(t *testing.T) {
	for name, c := range map[string]struct {
		tc             string
		code           int
		stdout, stderr string
	}{
		"pass":    {caseYAML, exitOK, "통과: TC 1개", ""},
		"warning": {caseYAML + "gaps: [{kind: undefined, question: q}]\n", exitOK, `::warning::gaps "demo-order.yaml"`, ""},
		"invalid": {caseYAML + "x: 1\n", exitFail, "", `오류 invalid "demo-order.yaml"`},
		"lint":    {strings.Replace(caseYAML, "shop.md", "none.md", 1), exitFail, "", `오류 source_missing "demo-order.yaml"`},
	} {
		t.Run(name, func(t *testing.T) {
			caseRepo(t, c.tc)
			code, stdout, stderr := exec("tc", "lint")
			if code != c.code || !strings.Contains(stdout, c.stdout) || !strings.Contains(stderr, c.stderr) {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
		})
	}
	t.Run("no_folder", func(t *testing.T) {
		caseRepo(t, caseYAML)
		if code, _, _ := exec("tc", "lint", "--tc", "none"); code != exitUndecidable {
			t.Errorf("종료 코드 %d", code)
		}
	})
}
