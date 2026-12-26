// Package triage는 실패의 원인 후보를 규칙으로 정하고, 사람의 확정과 함께 주간 분포를 센다.
// 계약은 docs/design/v0.2.md의 #11 절.
package triage

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
)

// Cause는 실패 원인이다.
type Cause string

// 원인 값. Unclassified는 후보에만 쓰고 확정값이 아니다.
const (
	Product      Cause = "product"
	Automation   Cause = "automation"
	Environment  Cause = "environment"
	Flaky        Cause = "flaky"
	Unclassified Cause = "unclassified"
)

// Causes는 보고에 쓰는 순서의 원인이다.
var Causes = []Cause{Product, Automation, Environment, Flaky, Unclassified}

// Failure는 실패한 TC 하나의 원인 후보다. Rules는 맞은 규칙 전부다.
type Failure struct {
	TC        string        `json:"tc"`
	Verdict   judge.Verdict `json:"verdict"`
	Candidate Cause         `json:"candidate"`
	Rules     []string      `json:"rules"`
	Rerun     judge.Verdict `json:"rerun,omitempty"` // 다시 실행하지 않았으면 ""
	// Symptom은 환경 규칙이 맞은 실패를 묶는 이름이다. 후보와 관계없이 남기고, 맞지 않았으면 ""다.
	Symptom Symptom `json:"symptom,omitempty"`
}

// Classified는 out/<실행 id>/triage.json의 내용이다. 오류 문구는 넣지 않는다.
type Classified struct {
	Version  int       `json:"version"` // 1
	RunID    string    `json:"run_id"`
	Failures []Failure `json:"failures"` // 0개여도 []
}

// call은 화면 이동과 요청을 하는 호출의 오류 앞부분이다. 요소를 기다리는 호출은 넣지 않는다.
const call = `^(?:TimeoutError: |Error: )?(?:page\.(?:goto|reload|goBack|goForward)|apiRequestContext\.\w+): `

var (
	connectionError = regexp.MustCompile(`net::ERR_CONNECTION_[A-Z_]+` +
		`|net::ERR_(?:NAME_NOT_RESOLVED|TIMED_OUT|ADDRESS_UNREACHABLE|NETWORK_CHANGED|INTERNET_DISCONNECTED|EMPTY_RESPONSE)\b` +
		`|\b(?:ECONNREFUSED|ECONNRESET|ETIMEDOUT|EHOSTUNREACH|ENOTFOUND|EAI_AGAIN)\b`)
	callTimeout = regexp.MustCompile(call + `.*\b(?:Timeout \d+ms|Test timeout of \d+ms) exceeded`)
	// 테스트 시간이 다 되면 진행 중이던 이동은 ERR_ABORTED로, 요청은 context 폐기로 끝난다.
	callCutOff    = regexp.MustCompile(call + `(?:.*net::ERR_ABORTED|Request context disposed)`)
	actionTimeout = regexp.MustCompile(`^(?:TimeoutError: |Error: )?locator\.\w+: (?:Timeout \d+ms|Test timeout of \d+ms) exceeded`)
)

// facts는 규칙이 보는 값이다.
type facts struct {
	errors []string
	status string // Playwright 결과
	codes  []string
	rerun  judge.Verdict
}

func (f facts) errorMatches(p *regexp.Regexp) bool {
	return slices.ContainsFunc(f.errors, p.MatchString)
}

func (f facts) hasCode(codes ...string) bool {
	return slices.ContainsFunc(f.codes, func(c string) bool { return slices.Contains(codes, c) })
}

func (f facts) onlyCodes(codes ...string) bool {
	return !slices.ContainsFunc(f.codes, func(c string) bool { return !slices.Contains(codes, c) })
}

// rules는 설계의 표 순서다. 처음 맞는 줄이 후보이고, 맞는 줄이 없으면 unclassified다.
var rules = []struct {
	name  string
	cause Cause
	match func(facts) bool
}{
	{"not_reproduced", Flaky, func(f facts) bool { return f.rerun == judge.Pass || f.rerun == judge.NeedsCheck }},
	{"connection", Environment, func(f facts) bool { return f.errorMatches(connectionError) }},
	{"navigation_timeout", Environment, func(f facts) bool {
		return f.errorMatches(callTimeout) || f.status == "timedOut" && f.errorMatches(callCutOff)
	}},
	{"log_unreadable", Environment, func(f facts) bool { return f.hasCode("log_unreadable") }},
	{"skipped", Automation, func(f facts) bool { return f.hasCode("skipped") }},
	// 버튼을 찾지 못해 멈춘 테스트도 뒤의 요청이 없어 missing이 나오므로 server_log보다 먼저 본다.
	{"action_timeout", Automation, func(f facts) bool {
		return f.errorMatches(actionTimeout) && f.onlyCodes("missing", "screen_failed")
	}},
	{"server_log", Product, func(f facts) bool {
		return f.hasCode("missing", "mismatch", "out_of_order", "unexpected_write")
	}},
}

// failed는 원인을 따지는 판정인지 확인한다. needs_check는 실패가 아니다.
func failed(v judge.Verdict) bool { return v == judge.Fail || v == judge.Undecidable }

// Classify는 파일을 읽지 않는다. rerun은 다시 실행하지 않았으면 nil이다.
func Classify(runID string, results []judge.Result, tests []report.Test, rerun []judge.Result) (Classified, error) {
	byTC := map[string]report.Test{}
	for _, t := range tests {
		byTC[t.TC] = t
	}
	again := map[string]judge.Verdict{}
	for _, r := range rerun {
		again[r.TC] = r.Verdict
	}
	out := Classified{Version: 1, RunID: runID, Failures: []Failure{}}
	for _, r := range results {
		if !failed(r.Verdict) {
			continue
		}
		t, ok := byTC[r.TC]
		if !ok {
			return Classified{}, fmt.Errorf("보고서에 없는 TC의 결과: %q", r.TC)
		}
		f := facts{errors: t.Errors, status: t.Status, rerun: again[r.TC]}
		for _, reason := range r.Reasons {
			f.codes = append(f.codes, reason.Code)
		}
		failure := Failure{TC: r.TC, Verdict: r.Verdict, Candidate: Unclassified, Rules: []string{}, Rerun: f.rerun}
		for _, rule := range rules {
			if !rule.match(f) {
				continue
			}
			if len(failure.Rules) == 0 {
				failure.Candidate = rule.cause
			}
			failure.Rules = append(failure.Rules, rule.name)
		}
		failure.Symptom = symptom(failure.Rules, f.errors)
		out.Failures = append(out.Failures, failure)
	}
	return out, nil
}
