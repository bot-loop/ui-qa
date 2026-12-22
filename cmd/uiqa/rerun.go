package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
)

// rerunCommand는 저장소 루트에서 judge 뒤에 실행한다. 다시 돌린 결과가 저장되면 판정과 관계없이 0이다.
func rerunCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("rerun", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	expectDir := flags.String("expect", filepath.Join("e2e", "expect"), "기대값 폴더")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) || *expectDir == "" {
		return usageError(stderr)
	}
	// 다시 돌릴 TC가 없어도 잘못 적은 경로는 오류다.
	required := isSet(flags, "expect")
	if _, err := expectedTCs(*expectDir, required); err != nil {
		_, _ = fmt.Fprintf(stderr, "기대값을 읽지 못함: %q\n", err.Error())
		return exitUsage
	}
	rerunID, err := runner.RerunID(*runID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%q\n", err.Error())
		return exitUsage
	}

	failed, err := failedTests(*runID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "다시 실행할 TC를 정하지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	if len(failed) == 0 {
		_, _ = fmt.Fprintln(stdout, "다시 실행할 TC가 없음")
		return exitOK
	}

	err = runner.Rerun(ctx,
		runner.CLI{Dir: "e2e", RunID: rerunID, Stdout: stdout, Stderr: stderr},
		runner.RerunConfig{RunID: *runID, OutDir: "out", Failed: failed, Now: time.Now})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "다시 실행하지 못함: %q\n", err.Error())
		if errors.Is(err, runner.ErrStore) {
			return exitStore
		}
		return exitUndecidable
	}

	code := judgeReport(judgeInput{runID: rerunID, expectDir: *expectDir, expectRequired: required, partial: true},
		stdout, stderr)
	if code == exitUsage || code == exitStore {
		return code
	}
	// judge의 1과 3은 판정일 수 있다. 결과가 저장됐는지로 가른다.
	if _, err := loadResults(rerunID); err != nil {
		return exitUndecidable
	}
	return exitOK
}

// failedTests는 fail과 undecidable인 TC의 테스트다. 건너뛴 테스트는 다시 돌려도 같아 뺀다.
func failedTests(runID string) ([]report.Test, error) {
	results, err := loadResults(runID)
	if err != nil {
		return nil, err
	}
	r, _, err := report.Load(reportPath(runID))
	if err != nil {
		return nil, err
	}
	byTC := map[string]report.Test{}
	for _, t := range r.Tests {
		byTC[t.TC] = t
	}
	var failed []report.Test
	for _, result := range results {
		skipped := slices.ContainsFunc(result.Reasons, func(r judge.Reason) bool { return r.Code == "skipped" })
		if skipped || result.Verdict != judge.Fail && result.Verdict != judge.Undecidable {
			continue
		}
		t, ok := byTC[result.TC]
		if !ok {
			return nil, fmt.Errorf("보고서에 없는 TC의 결과: %q", result.TC)
		}
		failed = append(failed, t)
	}
	return failed, nil
}
