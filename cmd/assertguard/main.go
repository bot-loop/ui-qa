// Command assertguard는 보호 경로의 단언·skip 변경을 검사하고 사람의 승인을 확인한다.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"

	"github.com/bot-loop/ui-qa/guard"
)

// 종료 코드는 docs/design/v0.1.md 「종료 코드」를 따른다.
const (
	exitOK          = 0
	exitFail        = 1
	exitUsage       = 2
	exitUndecidable = 3
	exitStore       = 4
)

const usage = `사용법: assertguard check --base <커밋> --head <커밋> [--json <파일>]
       assertguard gate --repo <소유자/저장소> --pr <번호> --base <커밋> --head <커밋> [--summary <파일>]`

// defaultAPIURL은 GITHUB_API_URL이 없을 때 쓴다.
const defaultAPIURL = "https://api.github.com"

var repoName = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return check(ctx, args[1:], stdout, stderr)
		case "gate":
			return gate(ctx, args[1:], stdout, stderr)
		}
	}
	_, _ = fmt.Fprintln(stderr, usage)
	return exitUsage
}

func check(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("base", "", "비교 기준 커밋")
	head := flags.String("head", "", "검사할 커밋")
	jsonPath := flags.String("json", "", "결과 JSON 파일. 없으면 stdout")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *base == "" || *head == "" {
		_, _ = fmt.Fprintln(stderr, usage)
		return exitUsage
	}

	report, err := inspect(ctx, ".", *base, *head)
	if err != nil {
		return inspectFailed(stderr, err)
	}
	printViolations(stderr, report)
	if err := writeJSON(stdout, *jsonPath, report); err != nil {
		_, _ = fmt.Fprintf(stderr, "결과를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	if len(report.Violations) > 0 {
		return exitFail
	}
	return exitOK
}

// gate는 위반이 있는 PR에 사람의 승인 라벨이 있는지 확인한다.
func gate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("gate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", "", "소유자/저장소")
	number := flags.Int("pr", 0, "PR 번호")
	base := flags.String("base", "", "비교 기준 커밋")
	head := flags.String("head", "", "PR의 head 커밋")
	summaryPath := flags.String("summary", "", "Markdown 요약 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 ||
		!repoName.MatchString(*repo) || *number <= 0 || *base == "" || *head == "" {
		_, _ = fmt.Fprintln(stderr, usage)
		return exitUsage
	}

	report, err := inspect(ctx, ".", *base, *head)
	if err != nil {
		return inspectFailed(stderr, err)
	}
	printViolations(stderr, report)

	// 위반이 없으면 API를 호출하지 않는다.
	var approver string
	var verdict error
	if len(report.Violations) > 0 {
		approver, verdict = approval(ctx, *repo, *number, *head)
	}
	if *summaryPath != "" {
		if err := os.WriteFile(*summaryPath, []byte(guard.Summary(report, approver, verdict)), 0o644); err != nil {
			_, _ = fmt.Fprintf(stderr, "요약을 쓰지 못함: %q\n", err.Error())
			return exitStore
		}
	}
	switch {
	case errors.Is(verdict, guard.ErrNotApproved):
		_, _ = fmt.Fprintf(stderr, "승인 없음: %q\nPR 작성자와 마지막 push를 한 사람이 아닌 사람이 %q 라벨을 떼고 다시 달 것\n",
			verdict.Error(), guard.ApprovalLabel)
		return exitFail
	case verdict != nil:
		_, _ = fmt.Fprintf(stderr, "승인을 확인하지 못함: %q\n", verdict.Error())
		return exitUndecidable
	case len(report.Violations) > 0:
		_, _ = fmt.Fprintf(stdout, "통과: %q가 승인함\n", approver)
	default:
		_, _ = fmt.Fprintln(stdout, "통과: 위반 없음")
	}
	return exitOK
}

func approval(ctx context.Context, repo string, number int, head string) (string, error) {
	client, err := guard.NewClient(cmp.Or(os.Getenv("GITHUB_API_URL"), defaultAPIURL), repo, os.Getenv("GITHUB_TOKEN"))
	if err != nil {
		return "", err
	}
	return guard.CheckApproval(ctx, client, number, head)
}

func inspectFailed(stderr io.Writer, err error) int {
	// 오류 문구에도 PR의 파일 이름이 들어간다.
	_, _ = fmt.Fprintf(stderr, "검사하지 못함: %q\n", err.Error())
	return exitUndecidable
}

// Before, After, Path는 PR에서 온 문구다. %q로 써서 Actions 명령('::')이 되지 않게 한다.
func printViolations(stderr io.Writer, report guard.Report) {
	for _, f := range report.Violations {
		_, _ = fmt.Fprintf(stderr, "위반 %s %q:%d before=%q after=%q\n", f.Code, f.Path, f.Line, f.Before, f.After)
	}
}

// inspect는 merge-base와 head의 파일 내용을 비교한다.
func inspect(ctx context.Context, repoDir, base, head string) (guard.Report, error) {
	from, err := guard.MergeBase(ctx, repoDir, base, head)
	if err != nil {
		return guard.Report{}, err
	}
	before, err := guard.LoadCommit(ctx, repoDir, from)
	if err != nil {
		return guard.Report{}, err
	}
	after, err := guard.LoadCommit(ctx, repoDir, head)
	if err != nil {
		return guard.Report{}, err
	}
	return guard.Check(ctx, before, after)
}

func writeJSON(stdout io.Writer, path string, report guard.Report) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if path == "" {
		_, err = stdout.Write(data)
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
