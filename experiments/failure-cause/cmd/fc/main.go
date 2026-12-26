// Command fc는 실패 원인 판정 실험(#63)을 준비하고 실행한다. 저장소 루트에서 실행한다.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
)

const usage = `사용법: fc check [--only <결함 id>] [--kind]
       fc run --out <폴더> [--kind]
       fc ask --out <폴더>
       fc score --out <폴더>
       fc up
       fc down`

const (
	criteriaPath = "experiments/failure-cause/criteria.yaml"
	promptPath   = "experiments/failure-cause/prompt.md"
)

var errUsage = errors.New(usage)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	switch {
	case errors.Is(err, errUsage), errors.Is(err, failurecause.ErrUndecided):
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "fc:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	// app과 front는 fc가 스스로 부른다.
	addr := flags.String("addr", "", "")
	logPath := flags.String("log", "", "")
	out := flags.String("out", "", "")
	only := flags.String("only", "", "")
	kind := flags.Bool("kind", false, "")
	if flags.Parse(args[1:]) != nil || flags.NArg() > 0 {
		return errUsage
	}
	allowed := map[string][]string{
		"app": {"addr", "log"}, "front": {"addr", "log"}, "check": {"only", "kind"},
		"run": {"out", "kind"}, "ask": {"out"}, "score": {"out"}, "up": {}, "down": {},
	}[args[0]]
	wrong := allowed == nil
	flags.Visit(func(f *flag.Flag) {
		ok := false
		for _, name := range allowed {
			ok = ok || f.Name == name
		}
		wrong = wrong || !ok
	})
	if wrong {
		return errUsage
	}
	switch args[0] {
	case "app", "front":
		if *addr == "" || *logPath == "" {
			return errUsage
		}
		if args[0] == "app" {
			return serveApp(ctx, *addr, *logPath, stdout)
		}
		return serveFront(ctx, *addr, *logPath)
	case "up":
		return up(ctx, stdout)
	case "down":
		return down(ctx)
	case "check":
		return check(ctx, *only, *kind, stdout)
	}
	if *out == "" {
		return errUsage
	}
	dir := filepath.Clean(*out)
	switch args[0] {
	case "run":
		return collect(ctx, dir, *kind, stdout)
	case "ask":
		return ask(ctx, dir, stdout)
	default:
		return score(ctx, dir, stdout)
	}
}
