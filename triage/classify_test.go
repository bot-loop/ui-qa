package triage

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

// 오류 첫 줄은 1.66.1에서 확인한 모양이다(report/testdata/errors.json).
func TestClassify(t *testing.T) {
	type in struct {
		status string
		errors []string
		codes  []string
		rerun  judge.Verdict
	}
	const (
		testTimeout = "Test timeout of 3000ms exceeded."
		click       = "Error: locator.click: Test timeout of 3000ms exceeded."
		aborted     = "Error: page.goto: net::ERR_ABORTED; maybe frame was detached?"
	)
	for name, c := range map[string]struct {
		in    in
		cause Cause
		rules []string
	}{
		"rerun_passed":      {in{codes: []string{"missing"}, rerun: judge.Pass}, Flaky, []string{"not_reproduced", "server_log"}},
		"rerun_needs_check": {in{codes: []string{"screen_failed"}, rerun: judge.NeedsCheck}, Flaky, []string{"not_reproduced"}},
		"rerun_failed":      {in{codes: []string{"mismatch"}, rerun: judge.Fail}, Product, []string{"server_log"}},
		"connection": {in{errors: []string{"Error: page.goto: net::ERR_CONNECTION_REFUSED at http://127.0.0.1:1/"},
			codes: []string{"missing"}}, Environment, []string{"connection", "server_log"}},
		"name_not_resolved": {in{errors: []string{"Error: page.goto: net::ERR_NAME_NOT_RESOLVED at http://nohost.invalid/"}},
			Environment, []string{"connection"}},
		"api_refused": {in{errors: []string{"Error: apiRequestContext.get: connect ECONNREFUSED 127.0.0.1:1"}},
			Environment, []string{"connection"}},
		"goto_timeout": {in{errors: []string{"TimeoutError: page.goto: Timeout 500ms exceeded."}},
			Environment, []string{"navigation_timeout"}},
		"api_timeout": {in{errors: []string{"TimeoutError: apiRequestContext.get: Timeout 500ms exceeded."}},
			Environment, []string{"navigation_timeout"}},
		"goto_test_timeout": {in{status: "timedOut", errors: []string{testTimeout, aborted}},
			Environment, []string{"navigation_timeout"}},
		"api_test_timeout": {in{status: "timedOut", errors: []string{testTimeout,
			"Error: apiRequestContext.get: Request context disposed."}}, Environment, []string{"navigation_timeout"}},
		"aborted_without_timeout": {in{status: "failed", errors: []string{aborted}}, Unclassified, []string{}},
		"test_timeout_only":       {in{status: "timedOut", errors: []string{testTimeout}}, Unclassified, []string{}},
		"locator_timeout": {in{status: "timedOut", errors: []string{testTimeout, click}, codes: []string{"screen_failed"}},
			Automation, []string{"action_timeout"}},
		"locator_action_timeout": {in{errors: []string{"TimeoutError: locator.click: Timeout 500ms exceeded."},
			codes: []string{"missing", "missing"}}, Automation, []string{"action_timeout", "server_log"}},
		"locator_timeout_with_mismatch": {in{errors: []string{click}, codes: []string{"missing", "mismatch"}},
			Product, []string{"server_log"}},
		"log_unreadable":   {in{codes: []string{"log_unreadable"}}, Environment, []string{"log_unreadable"}},
		"skipped":          {in{codes: []string{"skipped"}}, Automation, []string{"skipped"}},
		"out_of_order":     {in{codes: []string{"out_of_order"}}, Product, []string{"server_log"}},
		"unexpected_write": {in{codes: []string{"unexpected_write"}}, Product, []string{"server_log"}},
		"assertion_failed": {in{errors: []string{"Error: expect(page).toHaveTitle(expected) failed"},
			codes: []string{"screen_failed"}}, Unclassified, []string{}},
		"screen_diff": {in{codes: []string{"screen_diff"}}, Unclassified, []string{}},
		"log_empty":   {in{codes: []string{"log_empty"}}, Unclassified, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			result := judge.Result{TC: "demo-a", Verdict: judge.Fail}
			for _, code := range c.in.codes {
				result.Reasons = append(result.Reasons, judge.Reason{Code: code})
			}
			var rerun []judge.Result
			if c.in.rerun != "" {
				rerun = []judge.Result{{TC: "demo-a", Verdict: c.in.rerun}}
			}
			got, err := Classify("r1", []judge.Result{result},
				[]report.Test{{TC: "demo-a", Status: c.in.status, Errors: c.in.errors}}, rerun)
			if err != nil {
				t.Fatal(err)
			}
			got.Failures[0].Symptom = "" // TestSymptom이 봄
			want := []Failure{{TC: "demo-a", Verdict: judge.Fail, Candidate: c.cause, Rules: c.rules, Rerun: c.in.rerun}}
			if !reflect.DeepEqual(got.Failures, want) || got.Version != 1 || got.RunID != "r1" {
				t.Errorf("Classify() = %+v", got)
			}
		})
	}

	// 실제 보고서를 읽어 넣는다. 둘째 줄부터의 소스에 있는 ECONNREFUSED는 규칙에 걸리지 않는다.
	t.Run("source_mentions_econnrefused", func(t *testing.T) {
		r, _, err := report.Load("../report/testdata/errors.json")
		if err != nil {
			t.Fatal(err)
		}
		var results []judge.Result
		for _, test := range r.Tests {
			if test.Status != "passed" {
				results = append(results, judge.Result{TC: test.TC, Verdict: judge.Fail,
					Reasons: []judge.Reason{{Code: "screen_failed"}}})
			}
		}
		got, err := Classify("r1", results, r.Tests, nil)
		if err != nil {
			t.Fatal(err)
		}
		causes := map[string]Cause{}
		for _, f := range got.Failures {
			causes[f.TC] = f.Candidate
		}
		want := map[string]Cause{
			"refused": Environment, "dns": Environment, "api-refused": Environment, "goto-timeout": Environment,
			"goto-test-timeout": Environment, "reload-test-timeout": Environment, "api-timeout": Environment,
			"api-test-timeout": Environment, "click-test-timeout": Automation, "click-timeout": Automation,
			"assertion": Unclassified, "soft-twice": Unclassified,
		}
		if !reflect.DeepEqual(causes, want) {
			t.Errorf("후보 %v", causes)
		}
	})

	t.Run("not_failures", func(t *testing.T) {
		got, err := Classify("r1", []judge.Result{{TC: "demo-a", Verdict: judge.Pass}, {TC: "demo-b", Verdict: judge.NeedsCheck}}, nil, nil)
		if err != nil || got.Failures == nil || len(got.Failures) != 0 {
			t.Errorf("Classify() = %+v, %v", got, err)
		}
	})
	t.Run("not_in_report", func(t *testing.T) {
		if _, err := Classify("r1", []judge.Result{{TC: "demo-a", Verdict: judge.Undecidable}}, nil, nil); err == nil {
			t.Error("오류가 없음")
		}
	})
}

// judge가 낸 결과를 그대로 넣어 이유 코드의 글자가 같은지 본다.
func TestClassifyUsesJudgeCodes(t *testing.T) {
	want := func(method, path, event string) judge.Event {
		return judge.Event{Method: method, Path: path, Status: 200, Event: event}
	}
	line := func(tc, method, path string, status int, event string) serverlog.Record {
		return serverlog.Record{TestID: "r1." + tc + ".0", Method: method, Path: path, Status: status, Event: event}
	}
	first, second := want("GET", "/a", "a.viewed"), want("GET", "/b", "b.viewed")
	exp := map[string]judge.Expectation{}
	var tests []report.Test
	for _, tc := range []string{"missing", "mismatch", "order", "write", "screen", "skip"} {
		exp[tc] = judge.Expectation{TC: tc, Ordered: true, Events: []judge.Event{first, second}}
		test := report.Test{TC: tc, Status: "passed"}
		switch tc {
		case "screen":
			test.Status = "failed"
		case "skip":
			test.Status = "skipped"
		}
		tests = append(tests, test)
	}
	ok := func(tc string) []serverlog.Record {
		return []serverlog.Record{line(tc, "GET", "/a", 200, "a.viewed"), line(tc, "GET", "/b", 200, "b.viewed")}
	}
	log := slices.Concat(
		[]serverlog.Record{line("missing", "GET", "/a", 200, "a.viewed")},
		[]serverlog.Record{line("mismatch", "GET", "/a", 200, "a.viewed"), line("mismatch", "GET", "/b", 500, "b.viewed")},
		[]serverlog.Record{line("order", "GET", "/b", 200, "b.viewed"), line("order", "GET", "/a", 200, "a.viewed")},
		append(ok("write"), line("write", "POST", "/c", 201, "c.made")),
		ok("screen"),
	)
	classify := func(logErr error) map[string][]string {
		run := judge.Judge("r1", report.Report{Tests: tests}, log, logErr, exp, nil)
		// 버튼을 기다린 시간 초과가 있을 때 action_timeout이 missing과 screen_failed에만 맞는지도 본다.
		withClick := slices.Clone(tests)
		for i := range withClick {
			withClick[i].Errors = []string{"TimeoutError: locator.click: Timeout 500ms exceeded."}
		}
		got, err := Classify("r1", run.Results, withClick, nil)
		if err != nil {
			t.Fatal(err)
		}
		rules := map[string][]string{}
		for _, f := range got.Failures {
			rules[f.TC] = f.Rules
		}
		return rules
	}
	for name, c := range map[string]struct {
		got  map[string][]string
		want map[string][]string
	}{
		"log": {classify(nil), map[string][]string{
			"missing": {"action_timeout", "server_log"}, "mismatch": {"server_log"}, "order": {"server_log"},
			"write": {"server_log"}, "screen": {"action_timeout"}, "skip": {"skipped"},
		}},
		"unreadable": {classify(errors.New("깨짐")), map[string][]string{
			"missing": {"log_unreadable"}, "mismatch": {"log_unreadable"}, "order": {"log_unreadable"},
			"write": {"log_unreadable"}, "screen": {"log_unreadable"}, "skip": {"skipped"},
		}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: %v", name, c.got)
		}
	}
}
