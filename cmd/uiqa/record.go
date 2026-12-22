package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/bot-loop/bot-record/record"

	"github.com/bot-loop/ui-qa/guard"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/runrecord"
)

var (
	triggers          = []string{"human", "schedule", "interject", "bot"}
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)
)

// recordCommand는 저장소 루트에서 judge 뒤에 실행한다.
func recordCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("record", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	trigger := flags.String("trigger", "", "human, schedule, interject, bot")
	botVersion := flags.String("bot-version", "", "실행한 커밋")
	repository := flags.String("repository", "", "소유자/저장소")
	number := flags.Int("pr", 0, "PR 번호")
	base := flags.String("base", "", "assertguard의 비교 기준 커밋")
	head := flags.String("head", "", "assertguard로 검사할 커밋")
	outputBase := flags.String("output-base", "", "증거를 둔 URL이나 폴더")
	out := flags.String("out", filepath.Join("out", "spans.jsonl"), "span 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) ||
		!slices.Contains(triggers, *trigger) || *botVersion == "" || !repositoryPattern.MatchString(*repository) ||
		*number < 0 || (*base == "") != (*head == "") || *out == "" {
		return usageError(stderr)
	}

	run := runrecord.Run{
		RunID: *runID, BotVersion: *botVersion, Trigger: *trigger, Repository: *repository,
		PRNumber: *number, OutputBase: *outputBase, Assertguard: runrecord.AssertguardNotRun,
	}
	code := exitOK
	if *base != "" {
		// 검사를 못 해도 실행 기록은 남긴다.
		sha, result, err := assertguardResult(ctx, *base, *head)
		if err != nil {
			// 오류 문구에도 PR의 파일 이름이 들어간다.
			_, _ = fmt.Fprintf(stderr, "단언 검사를 하지 못함: %q\n", err.Error())
			result, code = runrecord.AssertguardError, exitUndecidable
		}
		run.ReviewSHA, run.Assertguard = sha, result
	}

	results, resultsErr := loadResults(*runID)
	if resultsErr == nil && len(results) == 0 {
		resultsErr = fmt.Errorf("판정한 TC가 없음")
	}
	if resultsErr != nil {
		_, _ = fmt.Fprintf(stderr, "판정 결과 없음: %q\n", resultsErr.Error())
		// TC 없이 실패한 실행도 span 하나로 남긴다.
		results, code = []judge.Result{{}}, exitUndecidable
	}

	spans := make([]record.Span, 0, len(results))
	for _, result := range results {
		// 파일의 빈 결과는 결과 없는 실행이 아니라 깨진 결과다.
		if resultsErr == nil && result.TC == "" {
			_, _ = fmt.Fprintln(stderr, "span을 만들지 못함: 결과에 bot.uiqa.tc_id가 없음")
			return exitStore
		}
		run.Result = result
		span, err := runrecord.Span(run)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "span을 만들지 못함: %q\n", err.Error())
			return exitStore
		}
		spans = append(spans, span)
	}
	if err := runrecord.Append(*out, spans); err != nil {
		_, _ = fmt.Fprintf(stderr, "span을 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	_, _ = fmt.Fprintf(stdout, "span %d개를 %q에 남김\n", len(spans), *out)
	return code
}

// loadResults는 judge가 쓴 결과를 읽는다.
func loadResults(runID string) ([]judge.Result, error) {
	data, err := os.ReadFile(filepath.Join("out", runID, "results.json"))
	if err != nil {
		return nil, err
	}
	var run judge.Run
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, err
	}
	if run.RunID != runID {
		return nil, fmt.Errorf("run_id %q가 실행 id와 다름", run.RunID)
	}
	return run.Results, nil
}

// assertguardResult는 cmd/assertguard check와 같이 merge-base와 head를 비교한다.
// sha는 head의 커밋 해시다. head를 해석했으면 검사가 실패해도 돌려준다.
func assertguardResult(ctx context.Context, base, head string) (sha, result string, err error) {
	if sha, err = guard.ResolveCommit(ctx, ".", head); err != nil {
		return "", "", err
	}
	report, err := guard.CheckCommits(ctx, ".", base, sha)
	if err != nil {
		return sha, "", err
	}
	if len(report.Violations) > 0 {
		return sha, runrecord.AssertguardViolation, nil
	}
	return sha, runrecord.AssertguardPass, nil
}
