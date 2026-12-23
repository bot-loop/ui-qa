package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bot-loop/bot-record/record"

	"github.com/bot-loop/ui-qa/draft"
	"github.com/bot-loop/ui-qa/runrecord"
)

// draftCommand는 저장소 루트에서 실행한다. --request는 모델 입력을 쓰고, --response는 모델 응답으로 TC 초안을 만든다.
// 모델은 부르지 않는다.
func draftCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("draft", flag.ContinueOnError)
	flags.SetOutput(stderr)
	specPath := flags.String("spec", "", "specs/<name>.md")
	request := flags.String("request", "", "모델 입력을 쓸 파일")
	response := flags.String("response", "", "모델 응답 파일")
	botVersion := flags.String("bot-version", "", "실행한 커밋")
	trigger := flags.String("trigger", "", "human, schedule, interject, bot")
	dir := flags.String("tc", "tc", "TC 폴더")
	out := flags.String("out", filepath.Join("out", "spans.jsonl"), "span 파일")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *specPath == "" ||
		(*request == "") == (*response == "") || *dir == "" || *out == "" {
		return usageError(stderr)
	}
	if *request != "" && (*botVersion != "" || *trigger != "") ||
		*response != "" && (*botVersion == "" || !slices.Contains(triggers, *trigger)) {
		return usageError(stderr)
	}

	spec, err := readSpec(*specPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "문서를 읽지 못함: %q\n", err.Error())
		return exitUsage
	}
	app, err := draft.DemoApp()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "앱 정보를 읽지 못함: %q\n", err.Error())
		return exitUndecidable
	}
	req, err := draft.NewRequest(spec, app)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "문서를 쓸 수 없음: %q\n", err.Error())
		return exitUsage
	}
	if *request != "" {
		if err := writeRequest(*request, req); err != nil {
			_, _ = fmt.Fprintf(stderr, "모델 입력을 쓰지 못함: %q\n", err.Error())
			return exitStore
		}
		_, _ = fmt.Fprintf(stdout, "모델 입력을 %q에 씀\n", *request)
		return exitOK
	}

	name, _ := spec.Name()
	fact := runrecord.Draft{BotVersion: *botVersion, Trigger: *trigger, Name: name, PromptVersion: req.PromptVersion}
	// fail은 TC를 만들지 않는 실행도 span으로 남긴다.
	fail := func(reason string) int {
		fact.FailureReason = reason
		span, err := runrecord.DraftSpan(fact)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "span을 만들지 못함: %q\n", err.Error())
			return exitStore
		}
		if err := runrecord.Append(*out, []record.Span{span}); err != nil {
			_, _ = fmt.Fprintf(stderr, "span을 쓰지 못함: %q\n", err.Error())
			return exitStore
		}
		return exitUndecidable
	}
	if spec.Taken, err = takenIDs(*dir); err != nil {
		_, _ = fmt.Fprintf(stderr, "TC 폴더를 읽지 못함: %q\n", err.Error())
		return fail("tc_unreadable")
	}
	result, res, rejected := draft.Generate(ctx, draft.Recorded{Path: *response}, spec, app)
	fact.Provider, fact.RequestModel, fact.ResponseModel = res.Provider, res.RequestModel, res.ResponseModel
	fact.InputTokens, fact.OutputTokens = res.InputTokens, res.OutputTokens
	if rejected != nil {
		// 오류 문구에는 모델이 쓴 글이 들어간다.
		_, _ = fmt.Fprintf(stderr, "초안을 만들지 않음: %q\n", rejected.Error())
		return fail("response_invalid")
	}
	fact.Cases = len(result.Cases)
	for _, c := range result.Cases {
		fact.Gaps += len(c.Gaps)
	}
	span, err := runrecord.DraftSpan(fact)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "span을 만들지 못함: %q\n", err.Error())
		return exitStore
	}

	if err := draft.Write(*dir, result.Cases); err != nil {
		_, _ = fmt.Fprintf(stderr, "TC를 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	if err := runrecord.Append(*out, []record.Span{span}); err != nil {
		// 기록 없는 초안을 남기지 않는다. 지우는 파일은 모두 위의 Write가 새로 만든 것이다.
		for _, c := range result.Cases {
			err = errors.Join(err, os.Remove(filepath.Join(*dir, c.ID+".yaml")))
		}
		_, _ = fmt.Fprintf(stderr, "span을 쓰지 못함: %q\n", err.Error())
		return exitStore
	}
	for _, c := range result.Cases {
		file := filepath.Join(*dir, c.ID+".yaml")
		_, _ = fmt.Fprintf(stdout, "초안 %q: 단계 %d개, gaps %d개\n", file, len(c.Steps), len(c.Gaps))
		if len(c.Gaps) > 0 {
			_, _ = fmt.Fprintf(stdout, "::warning::gaps %q 정해야 할 gaps %d개\n", file, len(c.Gaps))
		}
	}
	_, _ = fmt.Fprintf(stdout, "단계에서 gaps로 옮긴 것 %d개\n", result.Moved)
	_, _ = fmt.Fprintf(stdout, "gap 인용과 겹쳐 지운 단계 %d개\n", result.Dropped)
	return exitOK
}

// readSpec은 저장소 안의 일반 파일을 상한보다 1바이트 더 읽는다. 크기 판정은 draft.NewRequest가 한다.
func readSpec(path string) (draft.Spec, error) {
	spec := draft.Spec{Path: path}
	if _, ok := spec.Name(); !ok {
		return spec, errors.New("--spec은 specs/<name>.md이고 name은 TC id 형식이어야 함")
	}
	repo, err := os.OpenRoot(".")
	if err != nil {
		return spec, err
	}
	defer func() { _ = repo.Close() }()
	info, err := repo.Lstat(filepath.FromSlash(path))
	if err != nil {
		return spec, err
	}
	if !info.Mode().IsRegular() {
		return spec, errors.New("일반 파일이 아님: " + path)
	}
	f, err := repo.Open(filepath.FromSlash(path))
	if err != nil {
		return spec, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, draft.MaxDocument+1))
	spec.Text = string(data)
	return spec, err
}

// writeRequest는 있는 파일을 덮지 않는다.
func writeRequest(path string, req draft.Request) (err error) {
	data, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = f.Write(append(data, '\n'))
	return err
}

// takenIDs는 dir에 이미 있는 TC 이름이다. 대소문자를 가리지 않는 파일 시스템이 있어 소문자로 비교한다.
func takenIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(strings.ToLower(e.Name()), ".yaml"); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
