package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bot-loop/ui-qa/evidence"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
)

// evidenceCommand는 저장소 루트에서 judge 뒤에 실행한다.
func evidenceCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("evidence", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) {
		return usageError(stderr)
	}

	// 실행 문제는 judge가 걸렀다. 여기서는 보고서의 첨부와 대상 주소만 쓴다.
	r, _, err := report.Load(reportPath(*runID))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고서를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	runDir := filepath.Join("out", *runID)
	var run judge.Run
	data, err := os.ReadFile(filepath.Join(runDir, "results.json"))
	if err == nil {
		err = json.Unmarshal(data, &run)
	}
	if err == nil && run.RunID != *runID {
		err = fmt.Errorf("run_id %q가 실행 id와 다름", run.RunID)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "판정 결과를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}

	manifests, err := evidence.Collect(runDir, r, run)
	for _, m := range manifests {
		_, _ = fmt.Fprintf(stdout, "%s 파일 %d개, 없음 %d개\n", m.TC, len(m.Files), len(m.Missing))
		for _, missing := range m.Missing {
			_, _ = fmt.Fprintf(stdout, "::warning::%s %s 없음\n", m.TC, missing.Name)
		}
	}
	if err == nil {
		return exitOK
	}
	_, _ = fmt.Fprintf(stderr, "증거를 모으지 못함: %q\n", err.Error())
	if errors.Is(err, evidence.ErrRefused) {
		return exitUndecidable
	}
	return exitStore
}
