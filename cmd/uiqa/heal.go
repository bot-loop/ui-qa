package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bot-loop/ui-qa/heal"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
)

// healCommand는 저장소 루트에서 실행한다.
func healCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("heal", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실패한 실행 id")
	base := flags.String("base", "", "작업 사본을 만들 커밋")
	policy := flags.String("policy", "", "bot-guard 정책 파일")
	launcher := flags.String("launcher", "", "bot-guard 실행 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 ||
		!runIDPattern.MatchString(*runID) || *base == "" || *policy == "" || *launcher == "" {
		return usageError(stderr)
	}
	demo := os.Getenv("UIQA_DEMO_BIN")
	if !filepath.IsAbs(demo) {
		_, _ = fmt.Fprintln(stderr, "UIQA_DEMO_BIN에 빌드한 데모 실행 파일의 절대 경로가 필요함")
		return exitUsage
	}

	r, _, err := report.Load(reportPath(*runID))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고서를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	var failing []report.Test
	for _, t := range r.Tests {
		if t.Status != "passed" && t.Status != "skipped" {
			failing = append(failing, t)
		}
	}

	dir := filepath.Join("out", *runID, "_heal")
	proposal, err := heal.Propose(ctx,
		heal.Config{RepoDir: ".", Base: *base, Dir: dir, NodeModules: filepath.Join("e2e", "node_modules"), Failing: failing},
		heal.Launcher{Path: *launcher, Policy: *policy, Stdout: stdout, Stderr: stderr},
		// 실패한 실행이 고른 테스트만 다시 돌린다. 수리는 행동 선택자만 바꾸므로 제목이 같다.
		heal.Playwright{Demo: demo, Grep: runner.Grep(r.Tests), Stdout: stdout, Stderr: stderr})
	switch {
	case errors.Is(err, heal.ErrStore):
		_, _ = fmt.Fprintf(stderr, "%q\n", err.Error())
		return exitStore
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "수리하지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	// 위반의 Before와 After도 작업 사본에서 온 문구다.
	for _, f := range proposal.Guard.Violations {
		_, _ = fmt.Fprintf(stderr, "위반 %s %q:%d before=%q after=%q\n", f.Code, f.Path, f.Line, f.Before, f.After)
	}
	printProblems(stderr, proposal.After)
	_, _ = fmt.Fprintf(stdout, "%s: %s\n", proposal.Status, filepath.Join(dir, "heal.json"))
	if proposal.Status != heal.Proposed {
		return exitFail
	}
	return exitOK
}
