package runner

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// killDelay는 SIGTERM 뒤 프로세스를 강제로 끝내기까지 기다리는 시간이다.
const killDelay = 10 * time.Second

// Command는 GitHub 토큰을 넘기지 않고, 취소되면 SIGTERM을 먼저 보내는 명령을 만든다.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return key == "GH_TOKEN" || key == "GITHUB_TOKEN"
	})
	// SIGKILL은 자식이 샌드박스나 데모 서버를 정리할 틈이 없다.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killDelay
	return cmd
}
