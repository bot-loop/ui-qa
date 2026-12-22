package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bot-loop/ui-qa/agentdef"
)

// agentdefs는 <dir>의 healer 정의를 제한한 내용으로 바꿔 쓴다.
func agentdefs(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("agentdefs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "init-agents를 실행한 폴더")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *dir == "" {
		return usageError(stderr)
	}
	path := filepath.Join(*dir, ".claude", "agents", "playwright-test-healer.md")
	generated, err := os.ReadFile(path)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "정의를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	restricted, err := agentdef.RestrictHealer(generated)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "healer 정의를 제한하지 못함: %q\n", err.Error())
		return exitFail
	}
	if err := os.WriteFile(path, restricted, 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr, "정의를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	_, _ = fmt.Fprintf(stdout, "제한함: %s\n", path)
	return exitOK
}
