package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentdefsCommand(t *testing.T) {
	generated, err := os.ReadFile("../../agentdef/testdata/healer-1.66.1.md")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if code, _, _ := exec("agentdefs", "--dir", dir); code != exitUndecidable {
		t.Errorf("정의 없음: 종료 코드 %d", code)
	}
	path := filepath.Join(dir, ".claude", "agents", "playwright-test-healer.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, generated, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := exec("agentdefs", "--dir", dir); code != exitOK {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	// 이미 제한한 정의에 다시 적용하면 실패한다.
	if code, _, _ := exec("agentdefs", "--dir", dir); code != exitFail {
		t.Errorf("두 번째: 종료 코드 %d", code)
	}
}
