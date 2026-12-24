package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHealCommandPreconditions(t *testing.T) {
	chdir(t, "mixed")
	args := []string{"heal", "--run", "r1", "--base", "HEAD", "--policy", "p", "--launcher", "l"}
	t.Setenv("UIQA_DEMO_BIN", "")
	if code, _, _ := exec(args...); code != exitUsage {
		t.Errorf("데모 없음: 종료 코드 %d", code)
	}
	// git 저장소가 아닌 폴더라 base를 읽지 못한다.
	t.Setenv("UIQA_DEMO_BIN", "/demo")
	if code, _, _ := exec(args...); code != exitUndecidable {
		t.Errorf("base 없음: 종료 코드 %d", code)
	}
}

// healFixture는 실패한 실행 r1과 가짜 런처, npx를 두고 heal 인자와 npx 인자가 쌓이는 파일을 돌려준다.
// r1에는 실패한 demo-order와 통과한 demo-pass가 있다.
// 가짜 런처는 받은 인자를 npx 인자 옆의 launcher-args에 쓰고 작업 사본의 선택자를 바꾼다. 가짜 npx는 --list에만 specs의 목록을 쓰고 보고서는 쓰지 않는다.
func healFixture(t *testing.T, specs string) (args []string, calls string) {
	t.Helper()
	specRepo(t, "await page.locator('#a').click();\n")
	writeFile(t, "out/r1/_raw/report.json", `{"config":{"version":"1.66.1"},"suites":[{"specs":[{"title":"t","file":"a.spec.ts",
"tests":[{"annotations":[{"type":"tc","description":"demo-order"}],"expectedStatus":"passed","results":[{"status":"failed"}]}]},
{"title":"p","file":"a.spec.ts",
"tests":[{"annotations":[{"type":"tc","description":"demo-pass"}],"expectedStatus":"passed","results":[{"status":"passed"}]}]}]}]}`)
	bin := t.TempDir()
	launcher := filepath.Join(bin, "bot-guard")
	calls = filepath.Join(bin, "calls")
	for path, body := range map[string]string{
		launcher: "echo \"$@\" > " + filepath.Join(bin, "launcher-args") + "\necho \"await page.locator('#b').click();\" > tests/a.spec.ts\n",
		filepath.Join(bin, "npx"): "echo \"$@\" >> " + calls + `
case "$*" in *--list*)
  mkdir -p "$(dirname "$PLAYWRIGHT_JSON_OUTPUT_FILE")"
  echo '{"config":{"version":"1.66.1"},"suites":[{"specs":[` + specs + `]}]}' > "$PLAYWRIGHT_JSON_OUTPUT_FILE";;
esac
`,
	} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("UIQA_DEMO_BIN", "/demo")
	return []string{"heal", "--run", "r1", "--base", "HEAD", "--policy", "p", "--launcher", launcher}, calls
}

const (
	// reportedSpec은 보고서의 두 테스트다.
	reportedSpec = `{"title":"t","file":"a.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-order"}],"expectedStatus":"passed","results":[]}]},
{"title":"p","file":"a.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-pass"}],"expectedStatus":"passed","results":[]}]}`
	// draftSpec은 보고서의 테스트와 제목의 대소문자만 다르다.
	draftSpec = `{"title":"T","file":"a.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-draft"}],"expectedStatus":"passed","results":[]}]}`

	reportedGrep = "^(?:chromium a\\.spec\\.ts t(?: @\\S+)*|chromium a\\.spec\\.ts p(?: @\\S+)*)$"

	listCall = "--no-install playwright test --list --reporter=json --grep " + reportedGrep + "\n"
	testCall = "--no-install playwright test --grep " + reportedGrep + "\n"
)

// 수리는 실패한 테스트만 맡기고, 수리 뒤 다시 실행은 통과한 것까지 보고서에 있는 테스트를 모두 고른다.
func TestHealCommandRerunsReported(t *testing.T) {
	args, calls := healFixture(t, reportedSpec)
	// 가짜 npx는 보고서를 쓰지 않아 다시 실행의 확인에 실패한다.
	code, stdout, stderr := exec(args...)
	if code != exitUndecidable {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	if got, err := os.ReadFile(calls); err != nil || string(got) != listCall+testCall {
		t.Errorf("인자 = %q, %v", got, err)
	}
	prompt, err := os.ReadFile(filepath.Join(filepath.Dir(calls), "launcher-args"))
	if err != nil || !strings.Contains(string(prompt), "TC demo-order,") || strings.Contains(string(prompt), "demo-pass") {
		t.Errorf("런처 인자 = %q, %v", prompt, err)
	}
}

// --grep은 대소문자를 구분하지 않아 승인하지 않은 테스트까지 고를 수 있다.
func TestHealCommandRefusesCaseVariant(t *testing.T) {
	args, calls := healFixture(t, reportedSpec+","+draftSpec)
	code, stdout, stderr := exec(args...)
	if code != exitUndecidable || !strings.Contains(stderr, "demo-draft") {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	if got, err := os.ReadFile(calls); err != nil || string(got) != listCall {
		t.Errorf("인자 = %q, %v", got, err)
	}
	if _, err := os.Stat("out/r1/_heal/proposal.patch"); err == nil {
		t.Error("제안을 남김")
	}
}
