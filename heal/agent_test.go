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

const oneSpec = `{"title":"t","file":"a.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-add"}],"expectedStatus":"passed","results":[]}]}`

var listed = []report.Test{{TC: "demo-add", File: "a.spec.ts", Title: "t"}}

// npxBody는 --list에 specs의 목록을 쓰고, 실행에는 ran을 출력하고 body를 돌리는 sh 본문이다.
func npxBody(specs, body string) string {
	return `mkdir -p ../out/$UIQA_RUN_ID/_raw
case "$*" in *--list*)
  echo '{"config":{"version":"1.66.1"},"suites":[{"specs":[` + specs + `]}]}' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"
  exit 0;;
esac
echo "ran $@"
` + body
}

func TestPlaywrightTest(t *testing.T) {
	// 실패한 테스트가 있으면 1로 끝나지만 보고서를 읽는다.
	fakeNpx(t, npxBody(oneSpec, `test "$UIQA_DEMO_BIN" = /demo || exit 9
echo '{"config":{"version":"1.66.1"},"errors":[{"message":"boom"}]}' > ../out/$UIQA_RUN_ID/_raw/report.json
exit 1`))
	var out bytes.Buffer
	r, err := Playwright{Demo: "/demo", Tests: listed, Stdout: &out}.Test(t.Context(), workDir(t))
	if !errors.Is(err, ErrExit) {
		t.Fatalf("오류 = %v", err)
	}
	if len(r.Errors) != 1 {
		t.Errorf("report = %+v", r)
	}
	if want := "ran --no-install playwright test --grep ^(?:chromium a\\.spec\\.ts t(?: @\\S+)*)$\n"; out.String() != want {
		t.Errorf("인자 = %q", out.String())
	}
}

func TestPlaywrightNoReport(t *testing.T) {
	fakeNpx(t, npxBody(oneSpec, "exit 0"))
	var out bytes.Buffer
	if _, err := (Playwright{Tests: listed, Stdout: &out}).Test(t.Context(), workDir(t)); err == nil || out.Len() == 0 {
		t.Errorf("보고서 없는 실행: 오류 = %v, 출력 = %q", err, out.String())
	}
}

type writerFunc func()

func (f writerFunc) Write(p []byte) (int, error) { f(); return len(p), nil }

func TestPlaywrightCanceled(t *testing.T) {
	// 보고서를 쓴 뒤 취소돼도 결과로 쓰지 않는다. 실행이 시작되면 취소한다.
	fakeNpx(t, `mkdir -p ../out/$UIQA_RUN_ID/_raw
echo '{"config":{"version":"1.66.1"}}' > ../out/$UIQA_RUN_ID/_raw/report.json
`+npxBody(oneSpec, "exec sleep 30"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := Playwright{Tests: listed, Stdout: writerFunc(cancel)}.Test(ctx, workDir(t))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("오류 = %v", err)
	}
}

// 목록이 원래 보고서의 테스트와 다르면 실행하지 않는다.
func TestPlaywrightRefusesOtherTests(t *testing.T) {
	draft := strings.Replace(oneSpec, "demo-add", "demo-draft", 1)
	for name, specs := range map[string]string{
		"case":         oneSpec + "," + strings.Replace(draft, `"title":"t"`, `"title":"T"`, 1),
		"tag":          oneSpec + "," + strings.Replace(draft, `"title":"t"`, `"title":"t @draft"`, 1),
		"only_draft":   strings.Replace(draft, `"title":"t"`, `"title":"T"`, 1),
		"same_tc":      strings.Replace(oneSpec, `"title":"t"`, `"title":"T"`, 1),
		"duplicate_tc": oneSpec + "," + oneSpec,
		"nothing":      "",
	} {
		t.Run(name, func(t *testing.T) {
			fakeNpx(t, npxBody(specs, `echo '{"config":{"version":"1.66.1"}}' > ../out/$UIQA_RUN_ID/_raw/report.json`))
			var out bytes.Buffer
			_, err := Playwright{Tests: listed, Stdout: &out}.Test(t.Context(), workDir(t))
			if err == nil || errors.Is(err, ErrExit) || out.Len() != 0 {
				t.Errorf("오류 = %v, 출력 = %q", err, out.String())
			}
		})
	}
	// Tests가 비어도 전부 실행하지 않는다.
	t.Run("no_tests", func(t *testing.T) {
		fakeNpx(t, npxBody(oneSpec, "exit 0"))
		var out bytes.Buffer
		if _, err := (Playwright{Stdout: &out}).Test(t.Context(), workDir(t)); err == nil || out.Len() != 0 {
			t.Errorf("오류 = %v, 출력 = %q", err, out.String())
		}
	})
}
