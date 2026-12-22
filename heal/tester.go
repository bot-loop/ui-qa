package heal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
)

const testTimeout = 10 * time.Minute

// ErrExit는 보고서는 읽었지만 playwright가 0이 아닌 코드로 끝났다는 뜻이다. Tester는 보고서를 함께 돌려준다.
var ErrExit = errors.New("playwright가 실패 종료")

// Playwright는 workDir/e2e의 화면 테스트를 샌드박스 밖에서 실행하는 Tester다.
// CheckRepair를 통과한 작업 사본에만 쓴다.
type Playwright struct {
	Demo           string // 빌드한 데모 실행 파일의 절대 경로. 작업 사본에는 cmd/demo가 없다
	Grep           string // 비어 있지 않으면 이 식에 맞는 테스트만 실행한다
	Stdout, Stderr io.Writer
}

// Test는 새 실행 id로 테스트를 돌린다. 보고서가 있어도 종료 코드가 0이 아니면 ErrExit를 함께 돌려준다.
func (p Playwright) Test(ctx context.Context, workDir string) (report.Report, error) {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	runID := "heal-" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	args := []string{"--no-install", "playwright", "test"}
	if p.Grep != "" {
		args = append(args, "--grep", p.Grep)
	}
	cmd := runner.Command(ctx, "npx", args...)
	cmd.Dir = filepath.Join(workDir, "e2e")
	cmd.Env = append(cmd.Env, "UIQA_RUN_ID="+runID, "UIQA_DEMO_BIN="+p.Demo)
	cmd.Stdout, cmd.Stderr = p.Stdout, p.Stderr
	runErr := cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || (runErr != nil && !errors.As(runErr, &exit)) {
		return report.Report{}, fmt.Errorf("playwright 실행: %w", errors.Join(runErr, ctx.Err()))
	}
	r, _, err := report.Load(filepath.Join(workDir, "out", runID, "_raw", "report.json"))
	if err != nil {
		return report.Report{}, errors.Join(err, runErr)
	}
	if runErr != nil {
		return r, fmt.Errorf("%w: %w", ErrExit, runErr)
	}
	return r, nil
}
