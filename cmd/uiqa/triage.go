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
	"strings"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/triage"
)

// triageCommand는 저장소 루트에서 실행한다.
func triageCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "classify":
			return triageClassify(args[1:], stdout, stderr)
		case "lint":
			return triageLint(args[1:], stdout, stderr)
		case "report":
			return triageReport(args[1:], stdout, stderr)
		}
	}
	return usageError(stderr)
}

func triageClassify(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("triage classify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) {
		return usageError(stderr)
	}

	results, err := loadResults(*runID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "판정 결과를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	r, _, err := report.Load(reportPath(*runID))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고서를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	classified, err := triage.Classify(*runID, results, r.Tests, rerunResults(*runID, stdout, stderr))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "분류하지 못함: %q\n", err.Error())
		return exitUndecidable
	}

	if err := runner.WriteNew(filepath.Join("out", *runID, "triage.json"), classified); err != nil {
		_, _ = fmt.Fprintf(stderr, "후보를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	// TC id는 judge가 형식을 확인한 값이다.
	for _, f := range classified.Failures {
		_, _ = fmt.Fprintf(stdout, "%q 후보 %s %s\n", f.TC, f.Candidate, strings.Join(f.Rules, ", "))
	}
	_, _ = fmt.Fprintf(stdout, "실패 %d건의 원인 후보를 남김\n", len(classified.Failures))
	return exitOK
}

// rerunResults는 다시 실행한 결과다. 다시 실행하지 않았으면 nil이고, 폴더가 있는데 읽지 못하면 경고한다.
func rerunResults(runID string, stdout, stderr io.Writer) []judge.Result {
	rerunID, err := runner.RerunID(runID)
	if err != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join("out", rerunID)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	results, err := loadResults(rerunID)
	if err != nil {
		_, _ = fmt.Fprintln(stdout, "::warning::다시 실행한 결과를 읽지 못해 다시 실행하지 않은 것으로 봄")
		_, _ = fmt.Fprintf(stderr, "다시 실행한 결과: %q\n", err.Error())
		return nil
	}
	return results
}

func triageLint(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("triage lint", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "triage", "확정 파일 폴더")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *dir == "" {
		return usageError(stderr)
	}
	entries, err := os.ReadDir(*dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "확정 파일 폴더를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	bugs, err := triage.LoadEnvBugs(triage.EnvBugsPath(*dir))
	failed := err != nil
	if failed {
		_, _ = fmt.Fprintf(stderr, "오류 %q\n", err.Error())
	}
	files := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		files++
		c, err := triage.LoadConfirmed(filepath.Join(*dir, e.Name()))
		if err == nil {
			// 실행이 없으면 확정 항목이 가리키는 버그만 확인한다.
			_, _, err = triage.GroupEnvironment(nil, c, bugs)
		}
		if err != nil {
			// 파일 이름과 내용은 PR에서 온 문구다.
			_, _ = fmt.Fprintf(stderr, "오류 %q\n", err.Error())
			failed = true
		}
	}
	if failed {
		return exitFail
	}
	_, _ = fmt.Fprintf(stdout, "통과: 확정 파일 %d개, 환경 버그 %d개에 오류 없음\n", files, len(bugs))
	return exitOK
}

func triageReport(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("triage report", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("week", "", "2026-W52")
	runsDir := flags.String("runs", "", "내려받은 실행 폴더")
	dir := flags.String("dir", "triage", "확정 파일 폴더")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *name == "" || *runsDir == "" || *dir == "" {
		return usageError(stderr)
	}
	week, err := triage.ParseWeek(*name)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%q\n", err.Error())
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
	// 확정 파일이 없으면 모두 미확정이다.
	confirmed, err := triage.LoadConfirmed(filepath.Join(*dir, week.String()+".yaml"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		_, _ = fmt.Fprintf(stderr, "확정 파일: %q\n", err.Error())
		return exitUsage
	}
	d, err := triage.Tally(runs, confirmed)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "확정 파일: %q\n", err.Error())
		return exitUsage
	}
	if _, err := io.WriteString(stdout, triageSummary(week, runs, excluded, d, triage.Pending(runs, confirmed))); err != nil {
		_, _ = fmt.Fprintf(stderr, "보고를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	return exitOK
}

// triageSummary에는 LoadWeek가 형식을 확인한 값(run id, TC id, 원인)만 넣는다.
func triageSummary(week triage.Week, runs []triage.WeekRun, excluded int, d triage.Distribution,
	pending []triage.Unconfirmed) string {
	seeds := 0
	for _, r := range runs {
		if r.Selection.Mode == runner.ModeSeed {
			seeds++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## 실패 원인 %s\n\n- 실행 %d개(세지 않는 seed 실행 %d개), selection.json이 없는 폴더 %d개\n- 실패 %d건\n",
		week, len(runs), seeds, excluded, d.Total)
	b.WriteString("\n| 원인 | 확정 | 미확정 후보 |\n|---|---|---|\n")
	for _, c := range triage.Causes {
		confirmed := fmt.Sprint(d.Confirmed[c])
		if c == triage.Unclassified {
			confirmed = "-"
		}
		fmt.Fprintf(&b, "| %s | %s | %d |\n", c, confirmed, d.Pending[c])
	}
	if len(pending) > 0 {
		b.WriteString("\n### 확정할 실패\n\n| run | tc | 후보 |\n|---|---|---|\n")
		for _, u := range pending {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", u.Run, u.TC, u.Candidate)
		}
	}
	return b.String()
}
