package judge

import (
	"cmp"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

// Verdict는 TC 하나의 판정이다.
type Verdict string

// 판정 값. NeedsCheck는 사람이 기대값을 정하지 않았거나 작은 차이를 봐야 하는 상태다.
const (
	Pass        Verdict = "pass"
	Fail        Verdict = "fail"
	Undecidable Verdict = "undecidable"
	NeedsCheck  Verdict = "needs_check"
)

const (
	codeSkipped         = "skipped"
	codeLogUnreadable   = "log_unreadable"
	codeLogEmpty        = "log_empty"
	codeMissing         = "missing"
	codeMismatch        = "mismatch"
	codeOutOfOrder      = "out_of_order"
	codeUnexpectedWrite = "unexpected_write"
	codeScreenFailed    = "screen_failed"
	codeScreenDiff      = "screen_diff"
	codeScreenMissing   = "screen_missing"
	codeNoExpectation   = "no_expectation"
	codeScreenDiffSmall = "screen_diff_small"
	codeNoBaseline      = "no_baseline"
)

// Reason은 판정의 이유 하나다. Detail에는 로그와 첨부에서 온 문구가 들어간다.
type Reason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Line   int    `json:"line,omitempty"` // 근거 로그 줄 번호
}

// Result는 TC 하나의 판정과 근거다.
type Result struct {
	TC           string    `json:"tc"`
	Title        string    `json:"title"`
	Attempt      int       `json:"attempt"`
	ScreenStatus string    `json:"screen_status"`
	Verdict      Verdict   `json:"verdict"`
	Reasons      []Reason  `json:"reasons"`
	LogLines     []string  `json:"log_lines"` // 이 TC의 로그 원문
	ExpectDigest string    `json:"expect_digest,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	DurationMs   int64     `json:"duration_ms"`
}

// Run은 실행 하나의 판정이다.
type Run struct {
	RunID   string   `json:"run_id"`
	Results []Result `json:"results"` // TC id 순
	// NotInReport는 기대값 파일은 있는데 보고서에 없어 판정하지 않은 TC id다. id 순.
	NotInReport []string `json:"not_in_report,omitempty"`
}

// Judge는 보고서의 테스트마다 판정을 낸다. 파일을 읽지 않는다.
// logErr가 있으면 건너뛴 테스트를 뺀 모든 TC가 log_unreadable이다.
func Judge(runID string, r report.Report, log []serverlog.Record, logErr error, exp map[string]Expectation, baselines Baselines) Run {
	run := Run{RunID: runID, Results: []Result{}}
	for _, t := range r.Tests {
		result := Result{
			TC: t.TC, Title: t.Title, Attempt: t.Retry, ScreenStatus: t.Status,
			Reasons: []Reason{}, LogLines: []string{},
			StartedAt: t.StartedAt, DurationMs: t.Duration.Milliseconds(),
		}
		var lines []serverlog.Record
		if logErr == nil {
			testID := fmt.Sprintf("%s.%s.%d", runID, t.TC, t.Retry)
			for _, l := range log {
				if l.TestID == testID {
					lines = append(lines, l)
					result.LogLines = append(result.LogLines, l.Raw)
				}
			}
		}
		e, expected := exp[t.TC]
		result.ExpectDigest = e.Digest
		verdict, reasons := decide(t, lines, logErr, e, expected, baselines[t.TC])
		result.Verdict = verdict
		result.Reasons = append(result.Reasons, reasons...)
		run.Results = append(run.Results, result)
	}
	slices.SortStableFunc(run.Results, func(a, b Result) int { return cmp.Compare(a.TC, b.TC) })
	return run
}

// decide는 설계의 판정 표를 위에서부터 보고 처음 맞는 줄을 쓴다.
func decide(t report.Test, lines []serverlog.Record, logErr error, e Expectation, expected bool,
	baselines map[string]image.Image) (Verdict, []Reason) {
	one := func(v Verdict, code, detail string) (Verdict, []Reason) {
		return v, []Reason{{Code: code, Detail: detail}}
	}
	if t.Status == "skipped" {
		return one(Fail, codeSkipped, "테스트를 건너뜀")
	}
	if logErr != nil {
		return one(Undecidable, codeLogUnreadable, logErr.Error())
	}
	if expected {
		if len(lines) == 0 {
			return one(Undecidable, codeLogEmpty, "이 테스트의 로그 줄이 없음")
		}
		if reasons := match(e, lines); len(reasons) > 0 {
			return Fail, reasons
		}
	}
	if t.Status != "passed" {
		return one(Fail, codeScreenFailed, "Playwright 결과 "+t.Status)
	}
	if !expected {
		return one(NeedsCheck, codeNoExpectation, "기대값 파일이 없음")
	}
	screens := screenReasons(e, t.Attachments, baselines)
	for _, row := range []struct {
		code    string
		verdict Verdict
	}{
		{codeScreenDiff, Fail},
		{codeScreenMissing, Undecidable},
		{codeScreenDiffSmall, NeedsCheck},
		{codeNoBaseline, NeedsCheck},
	} {
		if len(screens[row.code]) > 0 {
			return row.verdict, screens[row.code]
		}
	}
	return Pass, nil
}
