package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/bot-loop/ui-qa/report"
)

const (
	listTimeout = 2 * time.Minute
	testTimeout = 10 * time.Minute
)

// CLI는 Dir(e2e)에서 npx --no-install playwright를 실행한다. 결과는 Dir/../out/<RunID>/_raw에 있다.
type CLI struct {
	Dir, RunID     string
	Stdout, Stderr io.Writer
}

func (c CLI) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := Command(ctx, "npx", append([]string{"--no-install", "playwright", "test"}, args...)...)
	cmd.Dir = c.Dir
	// PLAYWRIGHT_JSON_*은 설정의 보고서 경로를 바꾼다.
	cmd.Env = slices.DeleteFunc(cmd.Env, func(kv string) bool { return strings.HasPrefix(kv, "PLAYWRIGHT_JSON_") })
	cmd.Env = append(cmd.Env, "UIQA_RUN_ID="+c.RunID)
	cmd.Stderr = c.Stderr
	return cmd
}

// raw는 _raw의 파일 경로다. 파일이 이미 있으면 ErrStore다.
func (c CLI) raw(name string) (string, error) {
	path, err := filepath.Abs(filepath.Join(c.Dir, "..", "out", c.RunID, "_raw", name))
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w: %s가 이미 있거나 확인하지 못함", ErrStore, path)
	}
	return path, nil
}

// run은 명령을 실행하고 0이 아닌 종료인지 돌려준다. 시작하지 못하거나 취소되면 오류다.
func run(ctx context.Context, cmd *exec.Cmd) (exit error, err error) {
	runErr := cmd.Run()
	var exitErr *exec.ExitError
	if ctx.Err() != nil || (runErr != nil && !errors.As(runErr, &exitErr)) {
		return nil, fmt.Errorf("playwright 실행: %w", errors.Join(runErr, ctx.Err()))
	}
	return runErr, nil
}

// List는 테스트를 실행하지 않고 목록만 읽는다. grep이 있으면 list-selected.json에 쓴다.
func (c CLI) List(ctx context.Context, grep string) (report.Report, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	name, args := "list.json", []string{"--list", "--reporter=json"}
	if grep != "" {
		name, args = "list-selected.json", append(args, "--grep", grep)
	}
	path, err := c.raw(name)
	if err != nil {
		return report.Report{}, err
	}
	cmd := c.command(ctx, args...)
	cmd.Env = append(cmd.Env, "PLAYWRIGHT_JSON_OUTPUT_FILE="+path)
	exit, err := run(ctx, cmd)
	if err != nil {
		return report.Report{}, err
	}
	r, _, err := report.Load(path)
	if err != nil {
		return report.Report{}, errors.Join(err, exit)
	}
	// 0이 아닌 종료는 보고서의 errors에 이유가 있어야 한다. 없으면 목록이 온전한지 알 수 없다.
	if exit != nil && len(r.Errors) == 0 {
		return report.Report{}, fmt.Errorf("playwright --list: %w", exit)
	}
	return r, nil
}

// Test는 grep에 맞는 테스트를 실행한다. 0이 아닌 종료는 실패다.
func (c CLI) Test(ctx context.Context, grep string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	path, err := c.raw("report.json")
	if err != nil {
		return false, err
	}
	cmd := c.command(ctx, "--grep", grep)
	cmd.Stdout = c.Stdout
	exit, err := run(ctx, cmd)
	if err != nil {
		return false, err
	}
	if _, _, err := report.Load(path); err != nil {
		return false, errors.Join(err, exit)
	}
	return exit == nil, nil
}

// Environment는 읽지 못한 값을 비우고 Stderr에 경고를 쓴다.
func (c CLI) Environment(ctx context.Context) Environment {
	output := func(name string, args ...string) (string, bool) {
		cmd := Command(ctx, name, args...)
		cmd.Dir = c.Dir
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			_, _ = fmt.Fprintf(c.Stderr, "실행 환경을 읽지 못함: %s: %q\n", name, err.Error())
			return "", false
		}
		return strings.TrimSpace(out.String()), true
	}
	env := Environment{OS: runtime.GOOS + "/" + runtime.GOARCH}
	env.Commit, _ = output("git", "rev-parse", "HEAD")
	if status, ok := output("git", "status", "--porcelain"); ok {
		env.Dirty = status != ""
	}
	env.Node, _ = output("node", "--version")
	return env
}
