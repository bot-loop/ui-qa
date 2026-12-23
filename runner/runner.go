// Package runner는 승인된 에이전트용 TC를 골라 Playwright를 실행한다.
// 계약은 docs/design/v0.2.md의 #9 절.
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/testcase"
)

// Mode는 테스트를 고른 방식이다.
type Mode string

const (
	ModeApproved Mode = "approved"
	ModeSeed     Mode = "seed"
	ModeRerun    Mode = "rerun"
)

// Environment는 실행 환경이다. 모르는 값은 빈 문자열이다.
type Environment struct {
	Commit string `json:"commit"` // git rev-parse HEAD
	Dirty  bool   `json:"dirty"`  // 커밋하지 않은 변경이 있음
	OS     string `json:"os"`     // runtime.GOOS/GOARCH
	Node   string `json:"node"`   // node --version
}

// Selected는 실행하는 TC 하나다.
type Selected struct {
	ID         string `json:"id"`
	CaseDigest string `json:"case_digest"`
	File       string `json:"file"`
	Title      string `json:"title"`
}

// Excluded는 실행하지 않는 TC나 테스트다. Reason은 draft, human, no_case다.
type Excluded struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Selection은 out/<실행 id>/selection.json의 내용이다.
type Selection struct {
	Version     int         `json:"version"` // 1
	RunID       string      `json:"run_id"`
	Mode        Mode        `json:"mode"`
	RerunOf     string      `json:"rerun_of,omitempty"`
	StartedAt   time.Time   `json:"started_at"`
	Environment Environment `json:"environment"`
	TCs         []Selected  `json:"tcs"`
	Excluded    []Excluded  `json:"excluded"`
}

// Playwright는 화면 테스트 명령이다. 테스트는 가짜 구현을 쓴다.
type Playwright interface {
	List(ctx context.Context, grep string) (report.Report, error) // grep이 비면 전부
	// Test는 실패한 테스트가 있으면 false다. 보고서 없이 끝나면 오류다.
	Test(ctx context.Context, grep string) (passed bool, err error)
	Environment(ctx context.Context) Environment
}

// Config는 실행 하나의 입력이다. RunDir은 out/<실행 id>다.
type Config struct {
	RunID, RunDir string
	Cases         []testcase.Case
	SeedWhenEmpty bool
	Now           func() time.Time
}

var (
	ErrInput = errors.New("승인된 TC를 실행할 수 없음") // 종료 코드 2
	ErrStore = errors.New("선택을 저장하지 못함")      // 4
)

// list는 목록을 읽는다. 목록에는 결과가 없어 retried 같은 문제는 보지 않는다.
func list(ctx context.Context, p Playwright, grep string) ([]report.Test, error) {
	r, err := p.List(ctx, grep)
	if err != nil {
		return nil, fmt.Errorf("테스트 목록: %w", err)
	}
	for _, problem := range report.Check(r) {
		switch problem.Code {
		case "run_error", "no_tc", "duplicate_tc":
			return nil, fmt.Errorf("테스트 목록: %s %q", problem.Code, problem.Detail)
		}
	}
	return r.Tests, nil
}

func ids(tests []report.Test) []string {
	out := make([]string, len(tests))
	for i, t := range tests {
		out[i] = t.TC
	}
	slices.Sort(out)
	return out
}

// keys는 테스트마다 TC, 파일, describe 제목들, 제목을 이은 값이다.
func keys(tests []report.Test) []string {
	out := make([]string, len(tests))
	for i, t := range tests {
		out[i] = strings.Join(slices.Concat([]string{t.TC, t.File}, t.Suites, []string{t.Title}), " › ")
	}
	slices.Sort(out)
	return out
}

// Confirm은 selected만 고르는지 목록으로 확인한 --grep 식을 돌려준다.
// 제목의 태그와 대소문자 때문에 식이 다른 테스트까지 고를 수 있다.
func Confirm(ctx context.Context, p Playwright, selected []report.Test) (string, error) {
	grep := Grep(selected)
	matched, err := list(ctx, p, grep)
	if err != nil {
		return "", err
	}
	if want, got := keys(selected), keys(matched); !slices.Equal(want, got) {
		return "", fmt.Errorf("선택한 테스트 %q와 실행될 테스트 %q가 다름", want, got)
	}
	return grep, nil
}

// Run은 승인된 TC를 골라 selection.json을 남기고 실행한다. cases는 testcase.Lint를 통과한 것이어야 한다.
func Run(ctx context.Context, p Playwright, c Config) (passed bool, err error) {
	all, err := list(ctx, p, "")
	if err != nil {
		return false, err
	}
	selected, excluded, mode, err := Select(c.Cases, all, c.SeedWhenEmpty)
	if err != nil {
		return false, err
	}
	grep, err := Confirm(ctx, p, selected)
	if err != nil {
		return false, err
	}

	digests := map[string]string{}
	for _, tc := range c.Cases {
		digests[tc.ID] = tc.Digest
	}
	selection := Selection{
		Version: 1, RunID: c.RunID, Mode: mode, StartedAt: c.Now().UTC(),
		Environment: p.Environment(ctx), Excluded: excluded,
	}
	for _, t := range selected {
		selection.TCs = append(selection.TCs, Selected{t.TC, digests[t.TC], t.File, t.Title})
	}
	if err := WriteNew(filepath.Join(c.RunDir, "selection.json"), selection); err != nil {
		return false, fmt.Errorf("%w: %w", ErrStore, err)
	}
	return p.Test(ctx, grep)
}

// WriteNew는 v를 JSON으로 새 파일에 쓴다. 폴더가 없으면 만든다. 이미 있으면 오류다.
func WriteNew(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return CreateFile(path, append(data, '\n'))
}

// CreateFile은 data를 같은 폴더의 임시 파일에 쓴 뒤 path로 옮긴다. 쓰기가 실패하면 path를 만들지 않는다.
// path가 이미 있으면 덮지 않고 오류다.
func CreateFile(path string, data []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(f.Name()); err == nil {
			err = removeErr
		}
	}()
	_, err = f.Write(data)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return err
	}
	// Rename은 기존 파일을 덮으므로 대상이 있으면 실패하는 Link를 쓴다.
	return os.Link(f.Name(), path)
}
