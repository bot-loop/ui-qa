package main

import (
	"strings"
	"testing"
)

func TestReportCheckCommandPass(t *testing.T) {
	chdir(t, "mixed")
	if code, _, stderr := exec("report-check", "--run", "r1"); code != exitOK {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

// healer가 skip을 낸 실행은 CI의 이 명령에서 실패한다.
func TestReportCheckCommandSkipped(t *testing.T) {
	chdir(t, "all_skipped")
	code, _, stderr := exec("report-check", "--run", "r1")
	if code != exitFail || !strings.Contains(stderr, `문제 skipped tc="demo-b"`) {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

func TestReportCheckCommandNoReport(t *testing.T) {
	chdir(t, "mixed")
	if code, _, _ := exec("report-check", "--run", "none"); code != exitUndecidable {
		t.Errorf("종료 코드 %d", code)
	}
}
