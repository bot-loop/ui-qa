// Package heal은 healer를 작업 사본에서 돌리고 결과를 규칙 코드로 검사해 수리 제안을 만든다.
// 계약은 docs/design/v0.1.md의 #5 절.
package heal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/bot-loop/ui-qa/guard"
	"github.com/bot-loop/ui-qa/report"
)

// Agent는 workDir 안의 파일만 바꾼다. 실제 구현은 bot-guard로 감싼 Claude Code다.
type Agent interface {
	Repair(ctx context.Context, workDir string, failing []report.Test) error
}

// Tester는 workDir의 화면 테스트를 새 실행 id로 돌리고 보고서를 읽는다.
type Tester interface {
	Test(ctx context.Context, workDir string) (report.Report, error)
}

// Status는 제안의 결과다.
type Status string

// Proposed만 사람이 PR로 올릴 수 있다.
const (
	Proposed Status = "proposed"
	Rejected Status = "rejected"
	NoChange Status = "no_change"
)

// Proposal은 heal.json의 내용이다.
type Proposal struct {
	Status Status           `json:"status"`
	Guard  guard.Report     `json:"guard"`
	After  []report.Problem `json:"after"`
	Patch  string           `json:"-"` // proposal.patch로 저장
}

// Config는 수리 한 번의 입력이다.
type Config struct {
	RepoDir     string
	Base        string        // 커밋
	Dir         string        // out/<실행 id>/_heal
	NodeModules string        // e2e/node_modules
	Failing     []report.Test // 수리 대상
}

// ErrStore는 제안을 저장하지 못한 오류다.
var ErrStore = errors.New("제안을 저장하지 못함")

const (
	agentTimeout   = 10 * time.Minute
	codeNotPassed  = "not_passed"
	codeExitFailed = "exit_failed"
)

// Propose는 작업 사본에서 healer를 돌리고, 선택자만 바뀌었고 다시 실행해 통과하고 0으로 끝날 때만 제안을 만든다.
// 거부도 결과이며 오류는 확인이나 저장에 실패한 경우다. 에이전트가 실패하면 작업 사본을 지운다.
func Propose(ctx context.Context, cfg Config, a Agent, t Tester) (Proposal, error) {
	dir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return Proposal{}, err
	}
	base, err := guard.LoadCommit(ctx, cfg.RepoDir, cfg.Base)
	if err != nil {
		return Proposal{}, err
	}
	p := Proposal{
		Status: NoChange,
		Guard:  guard.Report{Violations: []guard.Finding{}, Selectors: []guard.Finding{}, Review: []guard.Finding{}},
		After:  []report.Problem{},
	}
	work := filepath.Join(dir, "work")
	if err := unpack(work, base, cfg.NodeModules); err != nil {
		return Proposal{}, err
	}
	if len(cfg.Failing) == 0 {
		return p, save(dir, p)
	}

	if err := repair(ctx, a, work, cfg.Failing); err != nil {
		return Proposal{}, errors.Join(fmt.Errorf("에이전트 실행: %w", err), os.RemoveAll(work))
	}

	after, err := guard.LoadDir(work)
	if err != nil {
		return Proposal{}, fmt.Errorf("작업 사본을 읽지 못함: %w", err)
	}
	if p.Guard, err = guard.CheckRepair(ctx, base, after); err != nil {
		return Proposal{}, err
	}
	if len(p.Guard.Violations) > 0 {
		p.Status = Rejected
		return p, save(dir, p)
	}

	// 위반이 없으면 다른 파일은 모두 base의 spec이고 달라진 것은 선택자 리터럴뿐이다.
	changed := guard.Files{}
	for name, content := range after {
		if !bytes.Equal(base[name], content) {
			changed[name] = content
		}
	}
	if len(changed) == 0 {
		return p, save(dir, p)
	}

	verify := filepath.Join(dir, "verify")
	next := maps.Clone(base)
	maps.Copy(next, changed)
	if err := unpack(verify, next, cfg.NodeModules); err != nil {
		return Proposal{}, err
	}
	result, err := t.Test(ctx, verify)
	if err != nil && !errors.Is(err, ErrExit) {
		return Proposal{}, fmt.Errorf("다시 실행: %w", err)
	}
	p.After = append(report.Check(result), notPassed(result, cfg.Failing)...)
	// 테스트가 모두 passed여도 teardown처럼 보고서에 남지 않는 실패가 있을 수 있다.
	if err != nil {
		p.After = append(p.After, report.Problem{Code: codeExitFailed, Detail: err.Error()})
	}
	if len(p.After) > 0 {
		p.Status = Rejected
		return p, save(dir, p)
	}
	if p.Patch, err = patch(ctx, base, changed); err != nil {
		return Proposal{}, err
	}
	p.Status = Proposed
	return p, save(dir, p)
}

// repair는 상한 시간 안에 끝나지 않은 실행을 실패로 본다.
func repair(ctx context.Context, a Agent, work string, failing []report.Test) error {
	ctx, cancel := context.WithTimeout(ctx, agentTimeout)
	defer cancel()
	if err := a.Repair(ctx, work, failing); err != nil {
		return err
	}
	return ctx.Err()
}

// notPassed는 다시 실행에서 통과하지 않은 테스트와 사라진 수리 대상을 돌려준다.
// 수리 대상이 아니던 테스트가 새로 실패해도 제안하지 않는다.
func notPassed(result report.Report, failing []report.Test) []report.Problem {
	var problems []report.Problem
	ran := map[string]bool{}
	for _, t := range result.Tests {
		ran[t.TC] = true
		if t.Status != "passed" {
			problems = append(problems, report.Problem{Code: codeNotPassed, TC: t.TC, Detail: t.Status})
		}
	}
	for _, t := range failing {
		if !ran[t.TC] {
			problems = append(problems, report.Problem{Code: codeNotPassed, TC: t.TC, Detail: "결과가 없음"})
		}
	}
	return problems
}

// unpack은 새 폴더 root에 파일을 풀고 node_modules를 e2e/ 밖에 링크로 둔다. root가 있으면 오류다.
func unpack(root string, files guard.Files, nodeModules string) error {
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		return err
	}
	if err := writeFiles(root, files); err != nil {
		return err
	}
	target, err := filepath.Abs(nodeModules)
	if err != nil {
		return err
	}
	return os.Symlink(target, filepath.Join(root, "node_modules"))
}

func writeFiles(root string, files guard.Files) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !filepath.IsLocal(name) {
			return fmt.Errorf("폴더 밖의 경로: %q", name)
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// patch는 저장소 루트에서 git apply로 적용할 수 있는 diff를 만든다.
func patch(ctx context.Context, base, changed guard.Files) (string, error) {
	tmp, err := os.MkdirTemp("", "uiqa-patch-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }() // 임시 폴더를 못 지워도 제안에는 영향이 없음
	before := guard.Files{}
	for name := range changed {
		before[name] = base[name]
	}
	if err := writeFiles(filepath.Join(tmp, "a"), before); err != nil {
		return "", err
	}
	if err := writeFiles(filepath.Join(tmp, "b"), changed); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", "diff", "--no-index", "--no-prefix", "--no-color", "--no-ext-diff", "--no-textconv", "a", "b")
	cmd.Dir = tmp
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// 다른 내용이 있으면 1로 끝난다.
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return "", fmt.Errorf("diff를 만들지 못함: %v: %s", err, stderr.String())
	}
	return stdout.String(), nil
}

// save는 heal.json과, 제안이 있으면 proposal.patch를 쓴다.
func save(dir string, p Proposal) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	if p.Status == Proposed {
		if err := os.WriteFile(filepath.Join(dir, "proposal.patch"), []byte(p.Patch), 0o644); err != nil {
			return fmt.Errorf("%w: %w", ErrStore, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "heal.json"), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	return nil
}
