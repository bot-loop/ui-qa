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

	"github.com/bot-loop/ui-qa/evidence"
	"github.com/bot-loop/ui-qa/issuedraft"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
)

// issueDraftCommand는 저장소 루트에서 judge와 evidence 뒤에 실행한다. 게시하지 않는다.
func issueDraftCommand(_ context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("issue-draft", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runID := flags.String("run", "", "실행 id")
	tc := flags.String("tc", "", "TC id")
	var in issuedraft.Input
	flags.StringVar(&in.Container, "container", "", "소유자/저장소")
	flags.StringVar(&in.EvidenceURL, "evidence-url", "", "CI artifact 링크")
	flags.StringVar(&in.TraceURL, "trace-url", "", "Trace Viewer가 읽을 trace.zip 주소")
	flags.StringVar(&in.EvidenceRef, "evidence-ref", "", "근거 객체 ID")
	situation := flags.String("situation", "", "상황 설명 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || !runIDPattern.MatchString(*runID) ||
		!judge.ValidID(*tc) || in.Container == "" || in.EvidenceURL == "" {
		return usageError(stderr)
	}
	if *situation != "" {
		data, err := os.ReadFile(*situation)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "상황 파일을 읽지 못함: %q\n", err.Error())
			return exitUsage
		}
		in.Situation = string(data)
	}

	var draft issuedraft.Draft
	err := loadIssueInput(&in, *runID, *tc)
	if err == nil {
		draft, err = issuedraft.Build(in)
	} else if !errors.Is(err, issuedraft.ErrInput) {
		_, _ = fmt.Fprintf(stderr, "실행 자료를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "초안을 만들지 않음: %q\n", err.Error())
		switch {
		case errors.Is(err, issuedraft.ErrInput):
			return exitUsage
		case errors.Is(err, issuedraft.ErrSensitive):
			return exitUndecidable
		}
		return exitStore
	}

	dir := filepath.Join("out", *runID, "_issue", *tc)
	if err := writeDraft(dir, draft); err != nil {
		_, _ = fmt.Fprintf(stderr, "초안을 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	for _, m := range draft.Missing {
		_, _ = fmt.Fprintf(stdout, "::warning::사람이 채울 것: %s\n", m)
	}
	_, _ = fmt.Fprintf(stdout, "초안을 만듦: %s\n", filepath.ToSlash(dir))
	return exitOK
}

// loadIssueInput은 out/<실행 id>/와 tc/, CODEOWNERS를 읽는다. 대상이 아닌 TC는 issuedraft.ErrInput이다.
func loadIssueInput(in *issuedraft.Input, runID, tc string) error {
	runDir := filepath.Join("out", runID)
	var err error
	if in.Selection, err = readSelection(runDir); err != nil {
		return err
	}
	if in.Selection.RunID != runID {
		return errors.New("selection.json의 run_id가 다름")
	}
	// 다시 실행과 seed에는 증거 manifest가 없어, 대상이 아닌 실행은 다른 자료를 읽기 전에 거부한다.
	if in.Selection.Mode != runner.ModeApproved {
		return fmt.Errorf("%w: approved 실행이 아님", issuedraft.ErrInput)
	}

	results, err := loadResults(runID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(results, func(r judge.Result) bool { return r.TC == tc })
	if i < 0 {
		return fmt.Errorf("%w: 판정 결과에 없는 TC", issuedraft.ErrInput)
	}
	in.Result = results[i]
	for _, s := range in.Selection.TCs {
		if s.ID == tc {
			in.File = s.File
		}
	}

	cases, _, err := testcase.Load("tc")
	if err != nil {
		return err
	}
	c := slices.IndexFunc(cases, func(c testcase.Case) bool { return c.ID == tc })
	if c < 0 {
		return fmt.Errorf("%w: TC 파일이 없거나 읽을 수 없음", issuedraft.ErrInput)
	}
	in.Case = cases[c]

	r, _, err := report.Load(reportPath(runID))
	if err != nil {
		return err
	}
	in.Playwright = r.Version

	var manifest evidence.Manifest
	if err := readJSONFile(filepath.Join(runDir, tc, "manifest.json"), &manifest); err != nil {
		return err
	}
	if manifest.RunID != runID || manifest.TC != tc {
		return errors.New("manifest.json의 run_id나 tc가 다름")
	}
	for _, f := range manifest.Files {
		in.Files = append(in.Files, f.Name)
	}

	// 분류하지 않은 실행도 초안을 만든다.
	var classified triage.Classified
	switch err := readJSONFile(filepath.Join(runDir, "triage.json"), &classified); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case classified.RunID != runID:
		return errors.New("triage.json의 run_id가 다름")
	}
	for _, f := range classified.Failures {
		if f.TC == tc {
			in.Failure = &f
		}
	}

	in.Codeowners, err = os.ReadFile(filepath.Join(".github", "CODEOWNERS"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func readJSONFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// writeDraft는 dir을 새로 만들어 쓴다. 이미 있으면 앞 초안을 덮지 않고 오류다.
func writeDraft(dir string, d issuedraft.Draft) error {
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	err = errors.Join(
		os.WriteFile(filepath.Join(dir, d.Params.Body), d.Content, 0o644),
		os.WriteFile(filepath.Join(dir, "issue.json"), append(data, '\n'), 0o644))
	if err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	return nil
}
