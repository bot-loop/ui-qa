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
// 가짜 런처는 작업 사본의 선택자를 바꾼다. 가짜 npx는 --list에만 specs의 목록을 쓰고 보고서는 쓰지 않는다.
func healFixture(t *testing.T, specs string) (args []string, calls string) {
	t.Helper()
	specRepo(t, "await page.locator('#a').click();\n")
	writeFile(t, "out/r1/_raw/report.json", `{"config":{"version":"1.66.1"},"suites":[{"specs":[{"title":"t","file":"a.spec.ts",
"tests":[{"annotations":[{"type":"tc","description":"demo-order"}],"expectedStatus":"passed","results":[{"status":"failed"}]}]}]}]}`)
	bin := t.TempDir()
	launcher := filepath.Join(bin, "bot-guard")
	calls = filepath.Join(bin, "calls")
	for path, body := range map[string]string{
		launcher: "echo \"await page.locator('#b').click();\" > tests/a.spec.ts\n",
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
	reportedSpec = `{"title":"t","file":"a.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-order"}],"expectedStatus":"passed","results":[]}]}`
	// draftSpec은 보고서의 테스트와 제목의 대소문자만 다르다.
	draftSpec = `{"title":"T","file":"a.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-draft"}],"expectedStatus":"passed","results":[]}]}`

	listCall = "--no-install playwright test --list --reporter=json --grep ^(?:chromium a\\.spec\\.ts t(?: @\\S+)*)$\n"
	testCall = "--no-install playwright test --grep ^(?:chromium a\\.spec\\.ts t(?: @\\S+)*)$\n"
)

// 수리 뒤 다시 실행은 실패한 실행의 보고서에 있는 테스트만 고른다.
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
