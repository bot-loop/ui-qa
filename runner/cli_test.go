package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeNpx는 PATH의 npx를 sh 스크립트로 바꾸고 e2e 폴더가 있는 CLI를 돌려준다.
func fakeNpx(t *testing.T, body string) (CLI, *bytes.Buffer) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := filepath.Join(t.TempDir(), "e2e")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	return CLI{Dir: dir, RunID: "r1", Stdout: &out, Stderr: &out}, &out
}

const oneTest = `{"config":{"version":"1.66.1"},"errors":[],"suites":[{"title":"a.spec.ts","specs":[{"title":"t","file":"a.spec.ts","tests":[{"expectedStatus":"passed","results":[]}]}]}]}`

func TestCLIList(t *testing.T) {
	c, out := fakeNpx(t, `echo "$@ run=$UIQA_RUN_ID token=${GH_TOKEN-}${GITHUB_TOKEN-}. dir=${PLAYWRIGHT_JSON_OUTPUT_DIR-}." >&2
mkdir -p ../out/r1/_raw
echo '`+oneTest+`' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"`)
	t.Setenv("GH_TOKEN", "a")
	t.Setenv("GITHUB_TOKEN", "b")
	t.Setenv("PLAYWRIGHT_JSON_OUTPUT_DIR", "/elsewhere")
	for _, grep := range []string{"", "^x$"} {
		r, err := c.List(t.Context(), grep)
		if err != nil || len(r.Tests) != 1 {
			t.Fatalf("List() = %+v, %v", r, err)
		}
	}
	want := "--no-install playwright test --list --reporter=json run=r1 token=. dir=.\n" +
		"--no-install playwright test --list --reporter=json --grep ^x$ run=r1 token=. dir=.\n"
	if out.String() != want {
		t.Errorf("인자 = %q", out.String())
	}
	for _, name := range []string{"list.json", "list-selected.json"} {
		if _, err := os.Stat(filepath.Join(c.Dir, "..", "out", "r1", "_raw", name)); err != nil {
			t.Error(err)
		}
	}
	// 같은 실행 id의 목록은 덮지 않는다.
	if _, err := c.List(t.Context(), ""); !errors.Is(err, ErrStore) {
		t.Errorf("err = %v", err)
	}
}

func TestCLIListFails(t *testing.T) {
	for name, body := range map[string]string{
		"no_file":          "exit 0",
		"exit_no_errors":   "mkdir -p ../out/r1/_raw; echo '" + oneTest + `' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"; exit 1`,
		"broken_with_exit": `mkdir -p ../out/r1/_raw; echo '{' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"; exit 1`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := fakeNpx(t, body)
			if r, err := c.List(t.Context(), ""); err == nil {
				t.Errorf("List() = %+v", r)
			}
		})
	}
}

func TestCLITest(t *testing.T) {
	report := "mkdir -p ../out/r1/_raw; echo '" + oneTest + "' > ../out/r1/_raw/report.json; "
	for name, c := range map[string]struct {
		body   string
		passed bool
		ok     bool
	}{
		"passed":    {report + "exit 0", true, true},
		"failed":    {report + "exit 1", false, true},
		"no_report": {"exit 0", false, false},
		"crashed":   {"exit 1", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			cli, out := fakeNpx(t, `echo "$@"; `+c.body)
			passed, err := cli.Test(t.Context(), "^a$")
			if passed != c.passed || (err == nil) != c.ok {
				t.Errorf("Test() = %v, %v", passed, err)
			}
			if !strings.Contains(out.String(), "--no-install playwright test --grep ^a$\n") {
				t.Errorf("인자 = %q", out.String())
			}
		})
	}
	t.Run("existing_report", func(t *testing.T) {
		cli, out := fakeNpx(t, `echo ran; `+report)
		if _, err := cli.Test(t.Context(), "a"); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		passed, err := cli.Test(t.Context(), "a")
		if passed || !errors.Is(err, ErrStore) || out.Len() != 0 {
			t.Errorf("Test() = %v, %v, %q", passed, err, out)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		cli, _ := fakeNpx(t, report)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if passed, err := cli.Test(ctx, "a"); passed || err == nil {
			t.Errorf("Test() = %v, %v", passed, err)
		}
	})
}

func TestCLIEnvironment(t *testing.T) {
	c, out := fakeNpx(t, "exit 0")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(c.Dir))
	env := c.Environment(t.Context())
	if env.OS != runtime.GOOS+"/"+runtime.GOARCH || env.Commit != "" || env.Dirty || !strings.Contains(out.String(), "실행 환경을 읽지 못함") {
		t.Errorf("Environment() = %+v, %q", env, out)
	}
}
