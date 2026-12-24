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

	"github.com/bot-loop/ui-qa/issuedraft"
	"github.com/bot-loop/ui-qa/triage"
)

// envDraftCommand는 저장소 루트에서 실행한다. 묶음마다 초안 하나를 만들고 게시하지 않는다.
func envDraftCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("env-draft", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("week", "", "2026-W52")
	runsDir := flags.String("runs", "", "내려받은 실행 폴더")
	dir := flags.String("dir", "triage", "확정 파일 폴더")
	only := flags.String("key", "", "이 묶음만")
	situation := flags.String("situation", "", "상황 설명 파일")
	var in issuedraft.EnvironmentInput
	flags.StringVar(&in.Container, "container", "", "이슈를 올릴 소유자/저장소")
	flags.StringVar(&in.Repository, "repository", "", "실행이 있는 소유자/저장소")
	flags.StringVar(&in.EvidenceRef, "evidence-ref", "", "근거 객체 ID")
	// 상황과 근거는 묶음마다 다르다.
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *name == "" || *runsDir == "" || *dir == "" ||
		in.Container == "" || in.Repository == "" || *only == "" && (*situation != "" || in.EvidenceRef != "") {
		return usageError(stderr)
	}
	usage := func(what string, err error) int {
		_, _ = fmt.Fprintf(stderr, "%s: %q\n", what, err.Error())
		return exitUsage
	}
	if *situation != "" {
		data, err := os.ReadFile(*situation)
		if err != nil {
			return usage("상황 파일을 읽지 못함", err)
		}
		in.Situation = string(data)
	}
	var err error
	if in.Week, err = triage.ParseWeek(*name); err != nil {
		return usage("주", err)
	}
	runs, _, err := triage.LoadWeek(*runsDir, in.Week)
	if err == nil && len(runs) == 0 {
		err = fmt.Errorf("%s의 실행이 0개", in.Week)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "실행을 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	confirmed, err := triage.LoadConfirmed(filepath.Join(*dir, in.Week.String()+".yaml"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return usage("확정 파일", err)
	}
	// 실행 id를 잘못 적은 확정이 조용히 빠지지 않게 한다.
	if _, err := triage.Tally(runs, confirmed); err != nil {
		return usage("확정 파일", err)
	}
	bugs, err := triage.LoadEnvBugs(triage.EnvBugsPath(*dir))
	if err != nil {
		return usage("환경 버그 파일", err)
	}
	groups, unlinked, err := triage.GroupEnvironment(runs, confirmed, bugs)
	if err != nil {
		return usage("확정 파일", err)
	}

	made, matched := 0, false
	for _, g := range groups {
		if *only != "" && g.Key != *only {
			continue
		}
		matched = true
		// 이슈가 있고 고친 뒤에 다시 나지 않았으면 새 이슈가 필요 없다.
		if g.Bug != nil && g.AfterFix() == 0 && (g.Bug.Issue != "" || !g.Bug.FixedAt.IsZero()) {
			_, _ = fmt.Fprintf(stdout, "%q는 이미 등록한 버그라 만들지 않음(%d번)\n", g.Key, len(g.Hits))
			continue
		}
		in.Group = g
		draft, err := issuedraft.BuildEnvironment(in)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%q의 초안을 만들지 않음: %q\n", g.Key, err.Error())
			switch {
			case errors.Is(err, issuedraft.ErrInput):
				return exitUsage
			case errors.Is(err, issuedraft.ErrSensitive):
				return exitUndecidable
			}
			return exitStore
		}
		folder := filepath.Join("out", "_env", in.Week.String(), g.Key)
		if err := writeDraft(folder, draft); err != nil {
			_, _ = fmt.Fprintf(stderr, "초안을 쓰지 못함: %q\n", err.Error())
			return exitStore
		}
		made++
		for _, m := range draft.Missing {
			_, _ = fmt.Fprintf(stdout, "::warning::%s에 사람이 채울 것: %s\n", g.Key, m)
		}
		_, _ = fmt.Fprintf(stdout, "초안을 만듦: %s\n", filepath.ToSlash(folder))
	}
	if *only != "" && !matched {
		return usage("key", fmt.Errorf("그 주에 없는 묶음: %s", *only))
	}
	_, _ = fmt.Fprintf(stdout, "초안 %d개, 묶지 못한 실패 %d건\n", made, len(unlinked))
	for _, h := range unlinked {
		_, _ = fmt.Fprintf(stdout, "묶지 못함: run %s, tc %s. 확정 항목에 bug를 적으면 묶임\n", h.Run, h.TC)
	}
	return exitOK
}
