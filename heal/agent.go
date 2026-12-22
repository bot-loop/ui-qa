package heal

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/bot-loop/ui-qa/report"
)

// killDelay는 SIGTERM 뒤 프로세스를 강제로 끝내기까지 기다리는 시간이다.
const killDelay = 10 * time.Second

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
	cmd := command(ctx, launcher, "run", "--policy", policy, "--",
		"claude", "-p", "--agent", "playwright-test-healer",
		"--tools", "Read,Edit,Grep,Glob", "--setting-sources", "project",
		"--strict-mcp-config", "--mcp-config", ".mcp.json", "--max-budget-usd", "2", prompt.String())
	cmd.Dir = filepath.Join(workDir, "e2e")
	cmd.Stdout, cmd.Stderr = l.Stdout, l.Stderr
	return cmd.Run()
}

// command는 GitHub 토큰을 넘기지 않고, 취소되면 SIGTERM을 먼저 보내는 명령을 만든다.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return key == "GH_TOKEN" || key == "GITHUB_TOKEN"
	})
	// SIGKILL은 런처가 샌드박스를 정리할 틈이 없다.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killDelay
	return cmd
}
