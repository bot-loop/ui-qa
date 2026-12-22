package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/bot-loop/ui-qa/report"
)

const (
	rerunSuffix = "-r1"
	// rerunTimeout은 CI job의 15분 안에 뒤 단계가 돌게 하는 전체 상한이다.
	rerunTimeout = 5 * time.Minute
)

var runIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidRunID는 실행 id 형식인지 확인한다. 실행 id는 폴더 이름이 된다.
func ValidRunID(id string) bool { return runIDPattern.MatchString(id) }

// RerunID는 runID를 한 번 더 돌리는 실행의 id다. 다시 실행한 실행은 다시 돌리지 않는다.
func RerunID(runID string) (string, error) {
	if strings.HasSuffix(runID, rerunSuffix) {
		return "", fmt.Errorf("다시 실행한 실행 %q는 다시 돌리지 않음", runID)
	}
	id := runID + rerunSuffix
	if !ValidRunID(id) {
		return "", fmt.Errorf("다시 실행 id %q가 실행 id 형식이 아님", id)
	}
	return id, nil
}

// RerunConfig는 다시 실행 하나의 입력이다. OutDir은 out이다.
type RerunConfig struct {
	RunID, OutDir string
	Failed        []report.Test
	Now           func() time.Time
}

// Rerun은 원래 실행에서 고른 TC 가운데 Failed만 새 실행 id로 한 번 더 돌린다.
// p는 RerunID의 실행을 돌리는 Playwright다. 원래 실행의 파일은 고치지 않고, 테스트 실패는 오류가 아니다.
func Rerun(ctx context.Context, p Playwright, c RerunConfig) error {
	rerunID, err := RerunID(c.RunID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, rerunTimeout)
	defer cancel()

	data, err := os.ReadFile(filepath.Join(c.OutDir, c.RunID, "selection.json"))
	if err != nil {
		return err
	}
	var original Selection
	if err := json.Unmarshal(data, &original); err != nil {
		return fmt.Errorf("원래 선택: %w", err)
	}
	failed := ids(c.Failed)
	tcs := slices.DeleteFunc(original.TCs, func(s Selected) bool { return !slices.Contains(failed, s.ID) })
	if len(tcs) != len(failed) {
		return errors.New("원래 선택에 없는 TC가 실패 목록에 있음")
	}

	grep, err := confirm(ctx, p, c.Failed)
	if err != nil {
		return err
	}
	selection := Selection{
		Version: 1, RunID: rerunID, Mode: ModeRerun, RerunOf: c.RunID, StartedAt: c.Now().UTC(),
		Environment: p.Environment(ctx), TCs: tcs, Excluded: []Excluded{},
	}
	if err := WriteNew(filepath.Join(c.OutDir, rerunID, "selection.json"), selection); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	_, err = p.Test(ctx, grep)
	return err
}
