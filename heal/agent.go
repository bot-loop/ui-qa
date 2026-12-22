package heal

import (
	"context"
	"io"
	"path/filepath"
	"strings"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
)

// Launcher는 bot-guard 런처로 감싼 Claude Code를 실행하는 Agent다.
// 쓰기 경로, 네트워크, 환경 변수는 Policy 파일이 정하고 런처가 강제한다.
type Launcher struct {
	Path           string // bot-guard 실행 파일
	Policy         string // 정책 파일
	Stdout, Stderr io.Writer
}

// Repair는 workDir/e2e에서 healer를 실행한다. 0이 아닌 종료(런처의 거부 125 포함)는 오류다.
func (l Launcher) Repair(ctx context.Context, workDir string, failing []report.Test) error {
	launcher, err := filepath.Abs(l.Path)
	if err != nil {
		return err
	}
	policy, err := filepath.Abs(l.Policy)
	if err != nil {
		return err
	}
	var prompt strings.Builder
	prompt.WriteString("실패한 테스트를 고칠 것. 목록:")
	for _, t := range failing {
		prompt.WriteString("\n- TC " + t.TC + ", 파일 tests/" + t.File)
	}
	cmd := runner.Command(ctx, launcher, "run", "--policy", policy, "--",
		"claude", "-p", "--agent", "playwright-test-healer",
		"--tools", "Read,Edit,Grep,Glob", "--setting-sources", "project",
		"--strict-mcp-config", "--mcp-config", ".mcp.json", "--max-budget-usd", "2", prompt.String())
	cmd.Dir = filepath.Join(workDir, "e2e")
	cmd.Stdout, cmd.Stderr = l.Stdout, l.Stderr
	return cmd.Run()
}
