package heal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/report"
)

// script는 실행 파일인 sh 스크립트를 만든다.
func script(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func workDir(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "e2e"), 0o755); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestLauncherCommand(t *testing.T) {
	launcher := filepath.Join(t.TempDir(), "bot-guard")
	script(t, launcher, `pwd -P; printf '%s\n' "$@"; echo "token=${GH_TOKEN-}${GITHUB_TOKEN-}."`)
	t.Setenv("GH_TOKEN", "a")
	t.Setenv("GITHUB_TOKEN", "b")
	work := workDir(t)
	var out bytes.Buffer
	l := Launcher{Path: launcher, Policy: "/p/policy.toml", Stdout: &out, Stderr: &out}
	if err := l.Repair(t.Context(), work, []report.Test{{TC: "demo-add", File: "cart.spec.ts"}}); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(work, "e2e"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		real, "run", "--policy", "/p/policy.toml", "--",
		"claude", "-p", "--agent", "playwright-test-healer",
		"--tools", "Read,Edit,Grep,Glob", "--setting-sources", "project",
		"--strict-mcp-config", "--mcp-config", ".mcp.json", "--max-budget-usd", "2",
		"실패한 테스트를 고칠 것. 목록:", "- TC demo-add, 파일 tests/cart.spec.ts", "token=.", "",
	}, "\n")
	if out.String() != want {
		t.Errorf("출력 = %q, want %q", out.String(), want)
	}
}

func TestLauncherRefused(t *testing.T) {
	launcher := filepath.Join(t.TempDir(), "bot-guard")
	script(t, launcher, "exit 125")
	err := Launcher{Path: launcher, Policy: "p"}.Repair(t.Context(), workDir(t), nil)
	if err == nil || !strings.Contains(err.Error(), "125") {
		t.Errorf("err = %v", err)
	}
}

// fakeNpx는 PATH의 npx를 바꾼다.
func fakeNpx(t *testing.T, body string) {
	t.Helper()
	bin := t.TempDir()
	script(t, filepath.Join(bin, "npx"), body)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestPlaywrightTest(t *testing.T) {
	// 실패한 테스트가 있으면 1로 끝나지만 보고서를 읽는다.
	fakeNpx(t, `test "$UIQA_DEMO_BIN" = /demo || exit 9
mkdir -p ../out/$UIQA_RUN_ID/_raw
echo '{"config":{"version":"1.66.1"},"errors":[{"message":"boom"}]}' > ../out/$UIQA_RUN_ID/_raw/report.json
exit 1`)
	r, err := Playwright{Demo: "/demo"}.Test(t.Context(), workDir(t))
	if !errors.Is(err, ErrExit) {
		t.Fatalf("오류 = %v", err)
	}
	if len(r.Errors) != 1 {
		t.Errorf("report = %+v", r)
	}
}

func TestPlaywrightNoReport(t *testing.T) {
	fakeNpx(t, "exit 0")
	if _, err := (Playwright{}).Test(t.Context(), workDir(t)); err == nil {
		t.Error("보고서 없는 실행이 통과함")
	}
}

func TestPlaywrightCanceled(t *testing.T) {
	fakeNpx(t, "exit 0")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (Playwright{}).Test(ctx, workDir(t)); err == nil {
		t.Error("취소된 실행이 통과함")
	}
}

// 수리 뒤에는 실패한 실행이 고른 테스트만 다시 돌린다.
func TestPlaywrightGrep(t *testing.T) {
	for grep, want := range map[string]string{
		"":          "--no-install playwright test\n",
		"^(?:a b)$": "--no-install playwright test --grep ^(?:a b)$\n",
	} {
		fakeNpx(t, `echo "$@"
mkdir -p ../out/$UIQA_RUN_ID/_raw
echo '{"config":{"version":"1.66.1"}}' > ../out/$UIQA_RUN_ID/_raw/report.json`)
		var out bytes.Buffer
		if _, err := (Playwright{Grep: grep, Stdout: &out}).Test(t.Context(), workDir(t)); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("Grep %q: 인자 = %q", grep, out.String())
		}
	}
}
