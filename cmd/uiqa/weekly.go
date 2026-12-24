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
	"time"

	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
	"github.com/bot-loop/ui-qa/weekly"
)

// weeklyCommand는 저장소 루트에서 실행한다.
func weeklyCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	return weeklyReport(args, stdout, stderr, time.Now())
}

func weeklyReport(args []string, stdout, stderr io.Writer, now time.Time) int {
	flags := flag.NewFlagSet("weekly", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("week", "", "2026-W52")
	runsDir := flags.String("runs", "", "내려받은 실행 폴더")
	tcDir := flags.String("tc", "tc", "TC 폴더")
	triagePath := flags.String("triage", "", "확정 파일. 없으면 triage/<주>.yaml")
	bugsPath := flags.String("env-bugs", triage.EnvBugsPath("triage"), "환경 버그 등록 파일. 주지 않았고 기본 파일도 없으면 0개")
	out := flags.String("out", "", "보고 파일. 없으면 stdout")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *name == "" || *runsDir == "" || *tcDir == "" {
		return usageError(stderr)
	}
	// 직접 준 빈 값은 기본값으로 바꾸지 않는다.
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["triage"] && *triagePath == "" || given["out"] && *out == "" {
		return usageError(stderr)
	}
	week, err := triage.ParseWeek(*name)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%q\n", err.Error())
		return exitUsage
	}
	if now.Before(week.End()) {
		_, _ = fmt.Fprintf(stderr, "%s는 %s에 끝남. 끝난 주만 보고함\n", week, week.End().Format(time.RFC3339))
		return exitUsage
	}

	runs, excluded, err := triage.LoadWeek(*runsDir, week)
	if err == nil && len(runs) == 0 {
		err = fmt.Errorf("%s의 실행이 0개", week)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "실행을 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	confirmed, err := weekConfirmed(*triagePath, week)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "확정 파일: %q\n", err.Error())
		return exitUsage
	}
	cases, problems, err := testcase.Load(*tcDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "TC 폴더를 읽지 못함: %q\n", err.Error())
		return exitUsage
	}
	if len(problems) > 0 {
		for _, p := range problems {
			_, _ = fmt.Fprintf(stderr, "TC 파일 %q: %q\n", p.File, p.Detail)
		}
		return exitUsage
	}
	bugs, err := triage.LoadEnvBugs(*bugsPath)
	// 직접 준 경로를 잘못 적었을 때 등록한 버그가 조용히 빠지지 않게 한다.
	if err == nil && given["env-bugs"] {
		_, err = os.Stat(*bugsPath)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "환경 버그 파일: %q\n", err.Error())
		return exitUsage
	}
	summary, err := weekly.Build(runs, excluded, confirmed, cases, bugs)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "집계하지 못함: %q\n", err.Error())
		if errors.Is(err, weekly.ErrConfirmed) {
			return exitUsage
		}
		return exitUndecidable
	}

	report := weekly.Markdown(summary)
	if *out == "" {
		_, err = io.WriteString(stdout, report)
	} else {
		err = writeNewReport(*out, report)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	return exitOK
}

// weekConfirmed는 path를 읽는다. path가 비면 triage/<주>.yaml을 읽고, 그 파일이 없으면 확정 0건이다.
func weekConfirmed(path string, week triage.Week) (triage.Confirmed, error) {
	optional := path == ""
	if optional {
		path = filepath.Join("triage", week.String()+".yaml")
	}
	c, err := triage.LoadConfirmed(path)
	if optional && errors.Is(err, fs.ErrNotExist) {
		return triage.Confirmed{Week: week}, nil
	}
	if err == nil && c.Week != week {
		err = fmt.Errorf("%s의 주 %s가 --week %s와 다름", path, c.Week, week)
	}
	return c, err
}

// writeNewReport는 있는 파일을 덮지 않는다.
func writeNewReport(path, report string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return runner.CreateFile(path, []byte(report))
}
