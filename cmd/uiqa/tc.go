package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/bot-loop/ui-qa/testcase"
)

// tcCommand는 저장소 루트에서 실행한다.
func tcCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "lint" {
		return usageError(stderr)
	}
	flags := flag.NewFlagSet("tc lint", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("tc", "tc", "TC 폴더")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 || *dir == "" {
		return usageError(stderr)
	}
	cases, failed, err := lintCases(*dir, stdout, stderr)
	switch {
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "TC를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	case failed:
		return exitFail
	}
	_, _ = fmt.Fprintf(stdout, "통과: TC %d개에 오류 없음\n", len(cases))
	return exitOK
}

// lintCases는 TC를 읽어 검사하고 문제를 출력한다. failed는 error 수준의 문제가 있는지다.
func lintCases(dir string, stdout, stderr io.Writer) (cases []testcase.Case, failed bool, err error) {
	cases, problems, err := testcase.Load(dir)
	if err != nil {
		return nil, false, err
	}
	linted, err := testcase.Lint(".", cases)
	if err != nil {
		return nil, false, err
	}
	// 파일 이름과 설명은 PR에서 온 문구다. %q로 써서 Actions 명령('::')이 되지 않게 한다.
	for _, p := range append(problems, linted...) {
		if p.Level == testcase.Error {
			failed = true
			_, _ = fmt.Fprintf(stderr, "오류 %s %q %q\n", p.Code, p.File, p.Detail)
			continue
		}
		_, _ = fmt.Fprintf(stdout, "::warning::%s %q %q\n", p.Code, p.File, p.Detail)
	}
	return cases, failed, nil
}
