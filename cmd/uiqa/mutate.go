package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bot-loop/ui-qa/mutate"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/serverlog"
)

// mutateCommand는 저장소 루트에서 judge 뒤에 실행한다. 기대값 파일은 읽기만 한다.
// 살아남은 것은 보고만 하고 0이다.
func mutateCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mutate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	expectDir := flags.String("expect", filepath.Join("e2e", "expect"), "기대값 폴더")
	docPath := flags.String("doc", "", "Markdown 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) || *expectDir == "" {
		return usageError(stderr)
	}

	r, problems, err := report.Load(reportPath(*runID))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고서를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	problems = blockingProblems(problems)
	if len(problems) > 0 {
		printProblems(stderr, problems)
		return exitUndecidable
	}
	if _, err := expectedTCs(*expectDir, isSet(flags, "expect")); err != nil {
		_, _ = fmt.Fprintf(stderr, "기대값을 읽지 못함: %q\n", err.Error())
		return exitUsage
	}
	expectations, baselines, err := loadExpected(*expectDir, r)
	switch {
	case errors.Is(err, errTCID):
		_, _ = fmt.Fprintf(stderr, "%q\n", err.Error())
		return exitUndecidable
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "기대값을 읽지 못함: %q\n", err.Error())
		return exitUsage
	}
	log, err := serverlog.Read(filepath.Join("out", *runID, "_raw", "server.jsonl"))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "서버 로그를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}

	result, err := mutate.Measure(*runID, r, log, expectations, baselines)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "측정하지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	// 문서를 쓸 수 없는데 mutation.json만 남으면 다시 실행할 때 지워야 한다.
	if *docPath != "" {
		if _, err := os.Lstat(*docPath); !errors.Is(err, fs.ErrNotExist) {
			_, _ = fmt.Fprintf(stderr, "문서를 쓰지 못함: %q\n", errors.Join(fs.ErrExist, err).Error())
			return exitStore
		}
		// filepath.Dir은 "none/../a.md"에서 없는 none을 지우므로 Split을 쓴다.
		if dir, _ := filepath.Split(*docPath); dir != "" {
			if _, err := os.Stat(dir); err != nil {
				_, _ = fmt.Fprintf(stderr, "문서의 상위 폴더를 확인하지 못함: %q\n", err.Error())
				return exitStore
			}
		}
	}
	if err := runner.WriteNew(filepath.Join("out", *runID, "mutation.json"), result); err != nil {
		_, _ = fmt.Fprintf(stderr, "결과를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	if *docPath != "" {
		if err := runner.CreateFile(*docPath, []byte(mutate.Markdown(result))); err != nil {
			_, _ = fmt.Fprintf(stderr, "문서를 쓰지 못함: %q\n", err.Error())
			return exitStore
		}
	}

	// TC id와 화면 이름은 형식을 확인한 값이다.
	survived := 0
	for _, row := range result.Rows {
		if row.Outcome == mutate.Detected {
			continue
		}
		_, _ = fmt.Fprintf(stdout, "%s %s %s %s\n", row.Outcome, row.TC, row.Operator, row.Target)
		if row.Outcome == mutate.Survived {
			survived++
			_, _ = fmt.Fprintf(stdout, "::warning::뒤집어도 통과: %s %s %s\n", row.TC, row.Operator, row.Target)
		}
	}
	for _, u := range result.Unmeasured {
		_, _ = fmt.Fprintf(stdout, "재지 않음 %s %s\n", u.TC, u.Verdict)
	}
	_, _ = fmt.Fprintf(stdout, "뒤집은 것 %d개, 살아남음 %d개, 재지 않은 TC %d개\n",
		len(result.Rows), survived, len(result.Unmeasured))
	if len(result.Unmeasured) > 0 || len(result.Rows) == 0 {
		return exitUndecidable
	}
	return exitOK
}
