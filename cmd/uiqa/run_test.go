package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// listJSON은 seed와 demo-order 테스트가 든 목록이다. --grep이 있으면 $SELECTED를 쓴다.
const (
	seedSpec  = `{"title":"연다","file":"seed.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-open"}],"expectedStatus":"passed","results":[]}]}`
	orderSpec = `{"title":"주문","file":"order.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-order"}],"expectedStatus":"passed","results":[]}]}`
)

func listJSON(specs ...string) string {
	return `{"config":{"version":"1.66.1"},"suites":[{"specs":[` + strings.Join(specs, ",") + `]}]}`
}

// fakePlaywright는 PATH의 npx를 바꾼다. 목록은 $ALL과 $SELECTED, 실행의 종료 코드는 $TEST_EXIT다.
func fakePlaywright(t *testing.T, selected string) {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
raw=../out/$UIQA_RUN_ID/_raw
mkdir -p $raw
case "$*" in
*--list*--grep*) echo "$SELECTED" > "$PLAYWRIGHT_JSON_OUTPUT_FILE" ;;
*--list*) echo "$ALL" > "$PLAYWRIGHT_JSON_OUTPUT_FILE" ;;
*) if [ -z "$NO_REPORT" ]; then echo "$SELECTED" > $raw/report.json; fi; exit $TEST_EXIT ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("e2e", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ALL", listJSON(seedSpec, orderSpec))
	t.Setenv("SELECTED", selected)
	t.Setenv("TEST_EXIT", "0")
	t.Setenv("NO_REPORT", "")
}

func TestRunCommandExitCodes(t *testing.T) {
	approved := strings.Replace(caseYAML, "status: draft", "status: approved", 1)
	const warning = "::warning::승인된 에이전트용 TC가 없어 seed만 실행"
	for name, c := range map[string]struct {
		tc       string
		selected string
		env      map[string]string
		args     []string
		code     int
		seed     bool
	}{
		"passed":       {approved, listJSON(orderSpec), nil, nil, exitOK, false},
		"failed":       {approved, listJSON(orderSpec), map[string]string{"TEST_EXIT": "1"}, nil, exitFail, false},
		"seed":         {caseYAML, listJSON(seedSpec), nil, []string{"--seed-when-empty"}, exitOK, true},
		"seed_failed":  {caseYAML, listJSON(seedSpec), map[string]string{"TEST_EXIT": "1"}, []string{"--seed-when-empty"}, exitFail, true},
		"lint_error":   {approved + "x: 1\n", listJSON(orderSpec), nil, nil, exitUsage, false},
		"no_test":      {approved, listJSON(orderSpec), map[string]string{"ALL": listJSON(seedSpec)}, nil, exitUsage, false},
		"list_failed":  {approved, listJSON(orderSpec), map[string]string{"ALL": "{"}, nil, exitUndecidable, false},
		"mismatch":     {approved, listJSON(seedSpec, orderSpec), nil, nil, exitUndecidable, false},
		"none":         {caseYAML, listJSON(seedSpec), nil, nil, exitUndecidable, false},
		"no_report":    {approved, listJSON(orderSpec), map[string]string{"NO_REPORT": "1"}, nil, exitUndecidable, false},
		"no_tc_folder": {approved, listJSON(orderSpec), nil, []string{"--tc", "none"}, exitUndecidable, false},
	} {
		t.Run(name, func(t *testing.T) {
			caseRepo(t, c.tc)
			writeFile(t, "e2e/expect/demo-order.yaml", expectYAML)
			fakePlaywright(t, c.selected)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			code, stdout, stderr := exec(append([]string{"run", "--run", "r1"}, c.args...)...)
			if code != c.code || strings.Contains(stdout, warning) != c.seed {
				t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
		})
	}
	t.Run("existing_run", func(t *testing.T) {
		caseRepo(t, approved)
		writeFile(t, "e2e/expect/demo-order.yaml", expectYAML)
		fakePlaywright(t, listJSON(orderSpec))
		for i, want := range []int{exitOK, exitStore} {
			if code, stdout, stderr := exec("run", "--run", "r1"); code != want {
				t.Errorf("%d번째 종료 코드 %d: %s%s", i+1, code, stdout, stderr)
			}
		}
	})
}
