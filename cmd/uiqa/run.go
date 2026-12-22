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
	"time"

	"github.com/bot-loop/ui-qa/runner"
)

// runCommand는 저장소 루트에서 실행한다.
func runCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	dir := flags.String("tc", "tc", "TC 폴더")
	seed := flags.Bool("seed-when-empty", false, "승인된 TC가 없으면 seed 테스트만 실행")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) || *dir == "" {
		return usageError(stderr)
	}
	cases, failed, err := lintCases(*dir, stdout, stderr)
	switch {
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "TC를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	case failed:
		return exitUsage
	}

	runDir := filepath.Join("out", *runID)
	passed, err := runner.Run(ctx,
		runner.CLI{Dir: "e2e", RunID: *runID, Stdout: stdout, Stderr: stderr},
		runner.Config{RunID: *runID, RunDir: runDir, Cases: cases, SeedWhenEmpty: *seed, Now: time.Now})
	if err != nil {
		// 오류 문구에는 테스트 코드의 제목이 들어간다.
		_, _ = fmt.Fprintf(stderr, "실행하지 못함: %q\n", err.Error())
		switch {
		case errors.Is(err, runner.ErrInput):
			return exitUsage
		case errors.Is(err, runner.ErrStore):
			return exitStore
		}
		return exitUndecidable
	}

	selection, err := readSelection(runDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "선택을 읽지 못함: %q\n", err.Error())
		return exitStore
	}
	if selection.Mode == runner.ModeSeed {
		_, _ = fmt.Fprintln(stdout, "::warning::승인된 에이전트용 TC가 없어 seed만 실행")
	}
	if !passed {
		return exitFail
	}
	return exitOK
}

func readSelection(runDir string) (runner.Selection, error) {
	var s runner.Selection
	data, err := os.ReadFile(filepath.Join(runDir, "selection.json"))
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(data, &s)
}
