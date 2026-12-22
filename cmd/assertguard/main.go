// Command assertguard는 보호 경로의 단언·skip 변경을 검사한다.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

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

const usage = "사용법: assertguard check --base <커밋> --head <커밋> [--json <파일>]"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "check" {
		_, _ = fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	return check(ctx, args[1:], stdout, stderr)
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
		// 오류 문구에도 PR의 파일 이름이 들어간다.
		_, _ = fmt.Fprintf(stderr, "검사하지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	// Before, After, Path는 PR에서 온 문구다. %q로 써서 Actions 명령('::')이 되지 않게 한다.
	for _, f := range report.Violations {
		_, _ = fmt.Fprintf(stderr, "위반 %s %q:%d before=%q after=%q\n", f.Code, f.Path, f.Line, f.Before, f.After)
	}
	if err := writeJSON(stdout, *jsonPath, report); err != nil {
		_, _ = fmt.Fprintf(stderr, "결과를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	if len(report.Violations) > 0 {
		return exitFail
	}
	return exitOK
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
