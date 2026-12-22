package main

import (
	"os"
	"path/filepath"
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

// 수리 뒤 다시 실행은 실패한 실행의 보고서에 있는 테스트만 고른다.
func TestHealCommandRerunsReported(t *testing.T) {
	const spec = "await page.locator('#a').click();\n"
	specRepo(t, spec)
	writeFile(t, "out/r1/_raw/report.json", `{"config":{"version":"1.66.1"},"suites":[{"specs":[{"title":"t","file":"a.spec.ts",
"tests":[{"annotations":[{"type":"tc","description":"demo-order"}],"expectedStatus":"passed","results":[{"status":"failed"}]}]}]}]}`)
	bin := t.TempDir()
	// 가짜 런처는 작업 사본의 선택자를 바꾸고, 가짜 npx는 인자를 남긴다.
	launcher := filepath.Join(bin, "bot-guard")
	args := filepath.Join(bin, "args")
	for path, body := range map[string]string{
		launcher:                  "echo \"await page.locator('#b').click();\" > tests/a.spec.ts\n",
		filepath.Join(bin, "npx"): "echo \"$@\" > " + args + "\n",
	} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("UIQA_DEMO_BIN", "/demo")
	// 가짜 npx는 보고서를 쓰지 않아 다시 실행의 확인에 실패한다.
	code, stdout, stderr := exec("heal", "--run", "r1", "--base", "HEAD", "--policy", "p", "--launcher", launcher)
	if code != exitUndecidable {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	got, err := os.ReadFile(args)
	want := "--no-install playwright test --grep ^(?:chromium a\\.spec\\.ts t(?: @\\S+)*)$\n"
	if err != nil || string(got) != want {
		t.Errorf("인자 = %q, %v", got, err)
	}
}
