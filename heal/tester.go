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
)

const testTimeout = 10 * time.Minute

// Playwright는 workDir/e2e의 화면 테스트를 샌드박스 밖에서 실행하는 Tester다.
// CheckRepair를 통과한 작업 사본에만 쓴다.
type Playwright struct {
	Demo           string // 빌드한 데모 실행 파일의 절대 경로. 작업 사본에는 cmd/demo가 없다
	Stdout, Stderr io.Writer
}

// Test는 새 실행 id로 테스트를 돌린다. 실패한 테스트가 있어도 보고서가 있으면 오류가 아니다.
func (p Playwright) Test(ctx context.Context, workDir string) (report.Report, error) {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	runID := "heal-" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	cmd := command(ctx, "npx", "--no-install", "playwright", "test")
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
	return r, nil
}
