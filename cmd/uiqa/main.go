// Command uiqa는 화면 QA의 규칙 코드를 실행한다.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"syscall"
)

// 종료 코드는 docs/design/v0.1.md 「종료 코드」를 따른다.
const (
	exitOK          = 0
	exitFail        = 1
	exitUsage       = 2
	exitUndecidable = 3
	exitStore       = 4
)

const usage = `사용법: uiqa report-check --run <실행 id>
       uiqa judge --run <실행 id> [--expect <폴더>] [--summary <파일>]
       uiqa evidence --run <실행 id>
       uiqa record --run <실행 id> --trigger <human|schedule|interject|bot> --bot-version <커밋> --repository <소유자/저장소>
                   [--pr <번호>] [--base <커밋> --head <커밋>] [--output-base <URL>] [--out <파일>]
       uiqa agentdefs --dir <폴더>
       uiqa heal --run <실행 id> --base <커밋> --policy <파일> --launcher <bot-guard 경로>
       uiqa tc lint [--tc <폴더>]
       uiqa run --run <실행 id> [--tc <폴더>] [--seed-when-empty]
       uiqa draft --spec specs/<name>.md --request <파일>
       uiqa draft --spec specs/<name>.md --response <파일> --bot-version <커밋> --trigger <human|schedule|interject|bot>
                  [--tc <폴더>] [--out <파일>]
       uiqa rerun --run <실행 id> [--expect <폴더>]
       uiqa triage classify --run <실행 id>
       uiqa triage lint [--dir <폴더>]
       uiqa triage report --week <2026-W52> --runs <폴더> [--dir <폴더>]
       uiqa mutate --run <실행 id> [--expect <폴더>] [--doc <Markdown 파일>]
       uiqa weekly --week <2026-W52> --runs <폴더> [--tc <폴더>] [--triage <파일>] [--env-bugs <파일>] [--out <파일>]
       uiqa issue-draft --run <실행 id> --tc <TC id> --container <소유자/저장소> --evidence-url <artifact URL>
                   [--trace-url <URL>] [--evidence-ref <객체 ID>] [--situation <파일>]
       uiqa env-draft --week <2026-W52> --runs <폴더> --container <소유자/저장소> --repository <소유자/저장소>
                   [--dir <폴더>] [--key <묶음> [--evidence-ref <객체 ID>] [--situation <파일>]]`

var runIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "report-check":
			return reportCheck(ctx, args[1:], stdout, stderr)
		case "judge":
			return judgeCommand(ctx, args[1:], stdout, stderr)
		case "evidence":
			return evidenceCommand(ctx, args[1:], stdout, stderr)
		case "record":
			return recordCommand(ctx, args[1:], stdout, stderr)
		case "agentdefs":
			return agentdefs(ctx, args[1:], stdout, stderr)
		case "heal":
			return healCommand(ctx, args[1:], stdout, stderr)
		case "tc":
			return tcCommand(ctx, args[1:], stdout, stderr)
		case "run":
			return runCommand(ctx, args[1:], stdout, stderr)
		case "draft":
			return draftCommand(ctx, args[1:], stdout, stderr)
		case "rerun":
			return rerunCommand(ctx, args[1:], stdout, stderr)
		case "triage":
			return triageCommand(ctx, args[1:], stdout, stderr)
		case "mutate":
			return mutateCommand(ctx, args[1:], stdout, stderr)
		case "weekly":
			return weeklyCommand(ctx, args[1:], stdout, stderr)
		case "issue-draft":
			return issueDraftCommand(ctx, args[1:], stdout, stderr)
		case "env-draft":
			return envDraftCommand(ctx, args[1:], stdout, stderr)
		}
	}
	return usageError(stderr)
}

func usageError(stderr io.Writer) int {
	_, _ = fmt.Fprintln(stderr, usage)
	return exitUsage
}
