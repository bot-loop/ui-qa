package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/bot-loop/ui-qa/report"
)

func reportPath(runID string) string {
	return filepath.Join("out", runID, "_raw", "report.json")
}

func reportCheck(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("report-check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) {
		return usageError(stderr)
	}
	r, problems, err := report.Load(reportPath(*runID))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고서를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	if len(problems) > 0 {
		printProblems(stderr, problems)
		return exitFail
	}
	_, _ = fmt.Fprintf(stdout, "통과: 테스트 %d개에 실행 문제 없음\n", len(r.Tests))
	return exitOK
}

// TC와 Detail은 테스트 코드에서 온 문구다. %q로 써서 Actions 명령('::')이 되지 않게 한다.
func printProblems(w io.Writer, problems []report.Problem) {
	for _, p := range problems {
		_, _ = fmt.Fprintf(w, "문제 %s tc=%q %q\n", p.Code, p.TC, p.Detail)
	}
}
