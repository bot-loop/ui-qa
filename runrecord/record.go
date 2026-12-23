// Package runrecord는 TC 실행 하나를 bot-record의 record.Span으로 만들어 JSON Lines 파일에 남긴다.
package runrecord

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bot-loop/bot-record/record"

	"github.com/bot-loop/ui-qa/judge"
)

const botID = "ui-qa"

// 화면 QA 전용 속성. record.Span.Validate는 이 이름을 모른다.
const (
	attrRunID       = "bot.uiqa.run_id"
	attrTC          = "bot.uiqa.tc_id"
	attrAttempt     = "bot.uiqa.attempt"
	attrVerdict     = "bot.uiqa.verdict"
	attrReason      = "bot.uiqa.reason"
	attrAssertguard = "bot.uiqa.assertguard"
)

// assertguard 결과. NotRun은 비교할 커밋이 없어 돌리지 않은 것이고, Error는 돌렸지만 검사하지 못한 것이다.
const (
	AssertguardPass      = "pass"
	AssertguardViolation = "violation"
	AssertguardNotRun    = "not_run"
	AssertguardError     = "error"
)

var (
	verdicts    = []judge.Verdict{judge.Pass, judge.Fail, judge.Undecidable, judge.NeedsCheck}
	assertguard = []string{AssertguardPass, AssertguardViolation, AssertguardNotRun, AssertguardError}
)

// Run은 TC 실행 하나의 사실이다. Result가 빈 값이면 판정 결과 없이 끝난 실행이다.
type Run struct {
	RunID                                      string // 다시 실행은 원래 실행과 task_key, attempt가 같아 이 값으로 구분한다
	BotVersion, Trigger, Repository, ReviewSHA string
	PRNumber                                   int
	Assertguard                                string // pass, violation, not_run, error
	OutputBase                                 string // artifact URL이나 로컬 폴더. 비면 bot.output_ref를 넣지 않음
	Result                                     judge.Result
}

// Span은 r을 record.Span으로 만들고 검사한다. 하나라도 어긋나면 span 없이 오류를 돌려준다.
// 로그 원문, 화면 문구, 오류 문구는 넣지 않는다.
func Span(r Run) (record.Span, error) {
	s := record.Span{
		record.BotID:      botID,
		record.BotVersion: r.BotVersion,
		record.Trigger:    r.Trigger,
		record.DataScope:  "internal",
		attrAssertguard:   r.Assertguard,
		attrRunID:         r.RunID,
	}
	// 저장소와 커밋은 PR 실행에만 넣는다.
	if r.PRNumber != 0 {
		s[record.PRNumber] = r.PRNumber
		if r.Repository != "" {
			s[record.Repository] = r.Repository
		}
		if r.ReviewSHA != "" {
			s[record.ReviewSHA] = r.ReviewSHA
		}
	}
	var errs []error
	if r.RunID == "" {
		errs = append(errs, fmt.Errorf("%s가 비었음", attrRunID))
	}
	if !slices.Contains(assertguard, r.Assertguard) {
		errs = append(errs, fmt.Errorf("%s 값이 허용 목록 밖: %q", attrAssertguard, r.Assertguard))
	}
	if res := r.Result; res.TC == "" && res.Verdict == "" {
		s[record.TaskKey] = botID + "/run"
		s[record.ExecutionStatus] = "failure"
		s[attrReason] = "no_results"
		if r.OutputBase != "" {
			s[record.OutputRef] = r.OutputBase
		}
	} else {
		errs = append(errs, addResult(s, res, r.OutputBase)...)
	}
	// 화면 판정은 그대로 두고 봇 실행을 실패로 남긴다.
	if r.Assertguard == AssertguardError {
		s[record.ExecutionStatus] = "failure"
	}
	if err := errors.Join(append(errs, s.Validate(nil))...); err != nil {
		return nil, err
	}
	return s, nil
}

// addResult는 판정 하나의 속성을 s에 넣고 전용 속성의 오류를 돌려준다.
func addResult(s record.Span, res judge.Result, outputBase string) (errs []error) {
	if !judge.ValidID(res.TC) {
		errs = append(errs, fmt.Errorf("%s 형식 오류: %q", attrTC, res.TC))
	}
	if res.Attempt < 0 {
		errs = append(errs, fmt.Errorf("%s 값이 음수: %d", attrAttempt, res.Attempt))
	}
	if !slices.Contains(verdicts, res.Verdict) {
		errs = append(errs, fmt.Errorf("%s 값이 허용 목록 밖: %q", attrVerdict, res.Verdict))
	}
	// 같은 TC의 재실행은 같은 task_key를 갖는다.
	s[record.TaskKey] = botID + "/" + res.TC
	s[record.ExecutionStatus] = status(res)
	s[record.LatencyMs] = res.DurationMs
	s[attrTC] = res.TC
	s[attrAttempt] = res.Attempt
	s[attrVerdict] = string(res.Verdict)
	if len(res.Reasons) > 0 {
		s[attrReason] = res.Reasons[0].Code
	}
	if res.ExpectDigest != "" {
		s[record.ExpectedSource] = "human"
		s[record.RuleVersion] = res.ExpectDigest
	}
	switch {
	case outputBase == "":
	case strings.Contains(outputBase, "://"):
		s[record.OutputRef] = outputBase + "#" + res.TC
	default:
		s[record.OutputRef] = strings.TrimSuffix(outputBase, "/") + "/" + res.TC
	}
	return errs
}

// status는 봇 실행의 상태다. 화면이 실패해도 판정을 냈으면 실행은 success다.
// 모르는 판정은 빈 값이라 Validate가 거부한다.
func status(res judge.Result) string {
	if res.ScreenStatus == "timedOut" {
		return "timeout"
	}
	switch res.Verdict {
	case judge.Pass, judge.Fail:
		return "success"
	case judge.Undecidable, judge.NeedsCheck:
		return "undecidable"
	}
	return ""
}

// Append는 spans를 path 끝에 한 줄씩 붙인다. 폴더가 없으면 만든다.
func Append(path string, spans []record.Span) (err error) {
	// 모두 직렬화한 뒤 한 번에 쓴다.
	var lines []byte
	for _, s := range spans {
		line, err := json.Marshal(s)
		if err != nil {
			return err
		}
		lines = append(append(lines, line...), '\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = f.Write(lines)
	return err
}
