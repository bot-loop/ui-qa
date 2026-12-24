package triage

import (
	"testing"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
)

func TestSymptom(t *testing.T) {
	for name, c := range map[string]struct {
		error, code string
		rerun       judge.Verdict
		want        Symptom
	}{
		"refused":     {"Error: page.goto: net::ERR_CONNECTION_REFUSED at http://127.0.0.1:1/", "missing", "", ConnectionRefused},
		"api_refused": {"Error: apiRequestContext.get: connect ECONNREFUSED 127.0.0.1:1", "", "", ConnectionRefused},
		"dns":         {"Error: page.goto: net::ERR_NAME_NOT_RESOLVED at http://nohost.invalid/", "", "", DNS},
		"reset":       {"Error: apiRequestContext.post: read ECONNRESET", "", "", ConnectionReset},
		"timed_out":   {"Error: page.goto: net::ERR_CONNECTION_TIMED_OUT at http://a/", "", "", ConnectTimeout},
		"offline":     {"Error: page.goto: net::ERR_INTERNET_DISCONNECTED at http://a/", "", "", NetworkUnreachable},
		"other":       {"Error: page.goto: net::ERR_CONNECTION_FAILED at http://a/", "", "", ConnectionOther},
		"navigation":  {"TimeoutError: page.goto: Timeout 500ms exceeded.", "", "", NavigationTimeout},
		"log":         {"", "log_unreadable", "", LogUnreadable},
		// 다시 실행해 통과하면 후보는 flaky지만 증상은 남는다.
		"rerun_passed": {"Error: page.goto: net::ERR_CONNECTION_REFUSED at http://a/", "", judge.Pass, ConnectionRefused},
		"product":      {"Error: expect(page).toHaveTitle(expected) failed", "mismatch", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			result := judge.Result{TC: "demo-a", Verdict: judge.Fail, Reasons: []judge.Reason{{Code: c.code}}}
			got, err := Classify("r1", []judge.Result{result}, []report.Test{{TC: "demo-a", Errors: []string{c.error}}},
				[]judge.Result{{TC: "demo-a", Verdict: c.rerun}})
			if err != nil {
				t.Fatal(err)
			}
			if got.Failures[0].Symptom != c.want {
				t.Errorf("%q, 기대 %q", got.Failures[0].Symptom, c.want)
			}
		})
	}
}
