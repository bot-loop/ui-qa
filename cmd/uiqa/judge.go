package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

// judgeCommand는 저장소 루트에서 실행한다.
func judgeCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("judge", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	expectDir := flags.String("expect", filepath.Join("e2e", "expect"), "기대값 폴더")
	summaryPath := flags.String("summary", "", "Markdown 요약 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) || *expectDir == "" {
		return usageError(stderr)
	}
	return judgeReport(judgeInput{
		runID: *runID, expectDir: *expectDir, expectRequired: isSet(flags, "expect"), summaryPath: *summaryPath,
	}, stdout, stderr)
}

// isSet은 플래그를 명령줄에 적었는지 확인한다.
func isSet(flags *flag.FlagSet, name string) (set bool) {
	flags.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

type judgeInput struct {
	runID, expectDir, summaryPath string
	expectRequired                bool // --expect를 적었으면 폴더가 있어야 한다
	partial                       bool // 일부 TC만 실행해 보고서에 없는 TC를 표시하지 않는다
}

func judgeReport(in judgeInput, stdout, stderr io.Writer) int {
	r, problems, err := report.Load(reportPath(in.runID))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "보고서를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	// TC를 정할 수 없거나 결과가 하나가 아니면 판정하지 않는다.
	blocking := []string{"no_tc", "duplicate_tc", "retried", "run_error"}
	problems = slices.DeleteFunc(problems, func(p report.Problem) bool { return !slices.Contains(blocking, p.Code) })
	if len(problems) > 0 {
		printProblems(stderr, problems)
		return exitUndecidable
	}

	withExpect, err := expectedTCs(in.expectDir, in.expectRequired)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "기대값을 읽지 못함: %q\n", err.Error())
		return exitUsage
	}
	expectations, baselines, err := loadExpected(in.expectDir, r)
	switch {
	case errors.Is(err, errTCID):
		_, _ = fmt.Fprintf(stderr, "%q\n", err.Error())
		return exitUndecidable
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "기대값을 읽지 못함: %q\n", err.Error())
		return exitUsage
	}

	log, logErr := serverlog.Read(filepath.Join("out", in.runID, "_raw", "server.jsonl"))
	result := judge.Judge(in.runID, r, log, logErr, expectations, baselines)
	if !in.partial {
		result.NotInReport = slices.DeleteFunc(withExpect, func(tc string) bool {
			return slices.ContainsFunc(r.Tests, func(t report.Test) bool { return t.TC == tc })
		})
	}

	if err := writeResults(filepath.Join("out", in.runID, "results.json"), result); err != nil {
		_, _ = fmt.Fprintf(stderr, "결과를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	if in.summaryPath != "" {
		if err := os.WriteFile(in.summaryPath, []byte(judgeSummary(result)), 0o644); err != nil {
			_, _ = fmt.Fprintf(stderr, "요약을 쓰지 못함: %q\n", err.Error())
			return exitStore
		}
	}
	printResults(stdout, stderr, result)

	count := countVerdicts(result)
	switch {
	case count[judge.Fail] > 0:
		return exitFail
	case count[judge.Undecidable] > 0 || len(result.Results) == 0:
		return exitUndecidable
	default:
		return exitOK
	}
}

var errTCID = errors.New("TC id 형식 오류")

// expectedTCs는 기대값 폴더에 파일이 있는 TC id를 id 순으로 돌려준다. required가 아니면 없는 폴더는 비어 있다.
// 읽지 않고 지나칠 이름(.yml, 대문자 확장자, TC id 형식이 아닌 .yaml)은 오류다.
func expectedTCs(dir string, required bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) && !required {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		if entry.IsDir() || !strings.EqualFold(ext, ".yaml") && !strings.EqualFold(ext, ".yml") {
			continue
		}
		id := strings.TrimSuffix(name, ext)
		if ext != ".yaml" || !judge.ValidID(id) {
			return nil, fmt.Errorf("%s: 기대값 파일 이름은 <TC id>.yaml이어야 함", filepath.Join(dir, name))
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

// loadExpected는 보고서에 있는 TC의 기대값과 기준 화면을 읽는다. 파일이 없는 TC는 넣지 않는다.
func loadExpected(dir string, r report.Report) (map[string]judge.Expectation, judge.Baselines, error) {
	expectations := map[string]judge.Expectation{}
	baselines := judge.Baselines{}
	for _, t := range r.Tests {
		// TC id는 테스트 코드에서 온 값이다. 경로와 출력에 쓰기 전에 형식을 확인한다.
		if !judge.ValidID(t.TC) {
			return nil, nil, fmt.Errorf("%w: %q", errTCID, t.TC)
		}
		e, err := judge.LoadExpectation(filepath.Join(dir, t.TC+".yaml"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		expectations[t.TC] = e
		if baselines[t.TC], err = judge.LoadBaselines(dir, e); err != nil {
			return nil, nil, err
		}
	}
	return expectations, baselines, nil
}

// writeResults는 임시 파일에 쓴 뒤 path로 옮긴다. path가 이미 있으면 덮지 않고 오류다.
func writeResults(path string, run judge.Run) (err error) {
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".results-*")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(f.Name()); err == nil {
			err = removeErr
		}
	}()
	_, err = f.Write(append(data, '\n'))
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return err
	}
	// Rename은 기존 파일을 덮으므로 대상이 있으면 실패하는 Link를 쓴다.
	return os.Link(f.Name(), path)
}

func countVerdicts(run judge.Run) map[judge.Verdict]int {
	count := map[judge.Verdict]int{}
	for _, r := range run.Results {
		count[r.Verdict]++
	}
	return count
}

func countLine(run judge.Run) string {
	count := countVerdicts(run)
	return fmt.Sprintf("통과 %d, 실패 %d, 판정 불가 %d, 확인 필요 %d",
		count[judge.Pass], count[judge.Fail], count[judge.Undecidable], count[judge.NeedsCheck])
}

func reasonCodes(reasons []judge.Reason) string {
	codes := make([]string, len(reasons))
	for i, r := range reasons {
		codes[i] = r.Code
		if r.Line > 0 {
			codes[i] += fmt.Sprintf("(로그 %d번 줄)", r.Line)
		}
	}
	return strings.Join(codes, ", ")
}

// TC id는 형식을 확인한 값이다. Detail은 로그와 첨부에서 온 문구라 %q로 쓴다.
func printResults(stdout, stderr io.Writer, run judge.Run) {
	for _, r := range run.Results {
		_, _ = fmt.Fprintln(stdout, strings.TrimSpace(fmt.Sprintf("%s %s %s", r.Verdict, r.TC, reasonCodes(r.Reasons))))
		if r.Verdict == judge.NeedsCheck {
			_, _ = fmt.Fprintf(stdout, "::warning::%s 확인 필요: %s\n", r.TC, reasonCodes(r.Reasons))
		}
		for _, reason := range r.Reasons {
			_, _ = fmt.Fprintf(stderr, "%s %s %q\n", r.TC, reason.Code, reason.Detail)
		}
	}
	for _, tc := range run.NotInReport {
		_, _ = fmt.Fprintf(stdout, "not_in_report %s\n::warning::%s 기대값은 있는데 보고서에 없음\n", tc, tc)
	}
	_, _ = fmt.Fprintln(stdout, countLine(run))
}

// judgeSummary에는 형식이 정해진 값(TC id, 판정, 이유 코드, 줄 번호)만 넣는다.
func judgeSummary(run judge.Run) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## 서버 로그 판정\n\n- %s\n", countLine(run))
	if len(run.NotInReport) > 0 {
		fmt.Fprintf(&b, "- 기대값은 있는데 보고서에 없는 TC: %s\n", strings.Join(run.NotInReport, ", "))
	}
	if len(run.Results) > 0 {
		b.WriteString("\n| TC | 판정 | 이유 |\n|---|---|---|\n")
		for _, r := range run.Results {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", r.TC, r.Verdict, reasonCodes(r.Reasons))
		}
	}
	return b.String()
}
