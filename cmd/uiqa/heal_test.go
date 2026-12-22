package main

import "testing"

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
