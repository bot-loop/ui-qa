package judge

import (
	"bytes"
	"errors"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/demo"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

var (
	added     = Event{"POST", "/api/cart", 201, "cart.item_added"}
	submitted = Event{"POST", "/api/orders", 201, "order.submitted"}
	rejected  = Event{"POST", "/api/orders", 422, "order.rejected"}
	viewed    = Event{"GET", "/cart", 200, "page.viewed"}
)

const (
	runID  = "r1"
	testID = "r1.demo-order.0"
)

func expectation() Expectation {
	return Expectation{TC: "demo-order", Ordered: true, Events: []Event{added, submitted}, Digest: "0123456789abcdef"}
}

// records는 testID의 요청 줄을 순서대로 만든다.
func records(testID string, events ...Event) []serverlog.Record {
	var out []serverlog.Record
	for i, e := range events {
		out = append(out, serverlog.Record{Line: i + 1, Raw: testID + " " + e.String(), Entry: serverlog.Entry{
			TestID: testID, Method: e.Method, Path: e.Path, Status: e.Status, Event: e.Event,
		}})
	}
	return out
}

type input struct {
	test      report.Test
	log       []serverlog.Record
	logErr    error
	exp       map[string]Expectation
	baselines Baselines
}

func matching() input {
	return input{
		test: report.Test{TC: "demo-order", Title: "주문", Status: "passed"},
		log:  records(testID, added, submitted),
		exp:  map[string]Expectation{"demo-order": expectation()},
	}
}

func (in input) judge(t *testing.T) Result {
	t.Helper()
	run := Judge(runID, report.Report{Tests: []report.Test{in.test}}, in.log, in.logErr, in.exp, in.baselines)
	if run.RunID != runID || len(run.Results) != 1 {
		t.Fatalf("Judge() = %+v", run)
	}
	return run.Results[0]
}

// check는 판정과 이유 코드(줄 번호 포함)를 확인한다.
func check(t *testing.T, got Result, verdict Verdict, reasons ...Reason) {
	t.Helper()
	type key struct {
		code string
		line int
	}
	keys := func(rs []Reason) []key {
		out := []key{}
		for _, r := range rs {
			out = append(out, key{r.Code, r.Line})
		}
		return out
	}
	if got.Verdict != verdict || !reflect.DeepEqual(keys(got.Reasons), keys(reasons)) {
		t.Errorf("판정 %s %+v, want %s %+v", got.Verdict, got.Reasons, verdict, reasons)
	}
}

func code(c string) Reason         { return Reason{Code: c} }
func at(c string, line int) Reason { return Reason{Code: c, Line: line} }

func TestJudge(t *testing.T) {
	t.Run("match", func(t *testing.T) {
		in := matching()
		in.test.StartedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		in.test.Duration = 1500 * time.Millisecond
		got := in.judge(t)
		want := Result{
			TC: "demo-order", Title: "주문", ScreenStatus: "passed", Verdict: Pass,
			Reasons:      []Reason{},
			LogLines:     []string{in.log[0].Raw, in.log[1].Raw},
			ExpectDigest: "0123456789abcdef",
			StartedAt:    in.test.StartedAt, DurationMs: 1500,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Judge() = %+v", got)
		}
	})
	t.Run("retry_attempt", func(t *testing.T) {
		in := matching()
		in.test.Retry = 1
		in.log = records("r1.demo-order.1", added, submitted)
		got := in.judge(t)
		check(t, got, Pass)
		if got.Attempt != 1 {
			t.Errorf("Attempt = %d", got.Attempt)
		}
	})
	t.Run("reads_are_allowed", func(t *testing.T) {
		in := matching()
		in.log = records(testID, viewed, added, Event{"HEAD", "/", 405, "request.method_not_allowed"},
			Event{"OPTIONS", "/", 405, "request.method_not_allowed"}, submitted, viewed)
		check(t, in.judge(t), Pass)
	})
	t.Run("skipped", func(t *testing.T) {
		in := matching()
		in.test.Status = "skipped"
		in.logErr = errors.New("broken")
		check(t, in.judge(t), Fail, code("skipped"))
	})
	t.Run("log_unreadable", func(t *testing.T) {
		in := matching()
		in.logErr = errors.New("broken")
		check(t, in.judge(t), Undecidable, code("log_unreadable"))
		in.exp = nil
		in.log = nil
		check(t, in.judge(t), Undecidable, code("log_unreadable"))
	})
	t.Run("log_empty", func(t *testing.T) {
		in := matching()
		in.log = nil
		got := in.judge(t)
		check(t, got, Undecidable, code("log_empty"))
		if got.LogLines == nil {
			t.Error("LogLines가 null로 저장됨")
		}
	})
	t.Run("other_test_id", func(t *testing.T) {
		in := matching()
		in.log = records("r1.demo-other.0", added, submitted)
		check(t, in.judge(t), Undecidable, code("log_empty"))
	})
	t.Run("other_run", func(t *testing.T) {
		in := matching()
		in.log = records("r0.demo-order.0", added, submitted)
		check(t, in.judge(t), Undecidable, code("log_empty"))
	})
	t.Run("missing", func(t *testing.T) {
		in := matching()
		in.log = records(testID, added)
		check(t, in.judge(t), Fail, code("missing"))
	})
	t.Run("status_mismatch", func(t *testing.T) {
		in := matching()
		in.log = records(testID, added, rejected)
		// 맞지 않은 POST 줄은 남은 쓰기 요청이기도 하다.
		check(t, in.judge(t), Fail, at("mismatch", 2), at("unexpected_write", 2))
	})
	t.Run("event_mismatch", func(t *testing.T) {
		in := matching()
		in.log = records(testID, added, Event{"POST", "/api/orders", 201, "order.rejected"})
		check(t, in.judge(t), Fail, at("mismatch", 2), at("unexpected_write", 2))
	})
	t.Run("mismatch_skips_used_line", func(t *testing.T) {
		in := matching()
		e := expectation()
		e.Events = []Event{rejected, submitted}
		in.exp["demo-order"] = e
		in.log = records(testID, submitted)
		check(t, in.judge(t), Fail, code("missing"))
	})
	t.Run("out_of_order", func(t *testing.T) {
		in := matching()
		in.log = records(testID, submitted, added)
		check(t, in.judge(t), Fail, at("out_of_order", 1))
	})
	t.Run("unordered_ok", func(t *testing.T) {
		in := matching()
		e := expectation()
		e.Ordered = false
		in.exp["demo-order"] = e
		in.log = records(testID, submitted, added)
		check(t, in.judge(t), Pass)
	})
	t.Run("ordered_prefers_later_line", func(t *testing.T) {
		in := matching()
		e := expectation()
		e.Events = []Event{added, viewed, submitted}
		in.exp["demo-order"] = e
		in.log = records(testID, viewed, added, viewed, submitted)
		check(t, in.judge(t), Pass)
	})
	t.Run("duplicate_order", func(t *testing.T) {
		in := matching()
		in.log = records(testID, added, submitted, submitted)
		check(t, in.judge(t), Fail, at("unexpected_write", 3))
	})
	t.Run("screen_passed_log_missing", func(t *testing.T) {
		in := matching()
		in.log = records(testID, added)
		got := in.judge(t)
		check(t, got, Fail, code("missing"))
		if got.ScreenStatus != "passed" {
			t.Errorf("ScreenStatus = %q", got.ScreenStatus)
		}
	})
	for _, status := range []string{"failed", "timedOut", "interrupted", ""} {
		t.Run("screen_failed_log_ok/"+status, func(t *testing.T) {
			in := matching()
			in.test.Status = status
			check(t, in.judge(t), Fail, code("screen_failed"))
		})
	}
	t.Run("screen_failed_without_expectation", func(t *testing.T) {
		in := matching()
		in.exp = nil
		in.test.Status = "failed"
		check(t, in.judge(t), Fail, code("screen_failed"))
	})
	t.Run("no_expectation", func(t *testing.T) {
		in := matching()
		in.exp = nil
		got := in.judge(t)
		check(t, got, NeedsCheck, code("no_expectation"))
		if got.ExpectDigest != "" {
			t.Errorf("ExpectDigest = %q", got.ExpectDigest)
		}
	})
	judgeScreens(t)
}

// judgeScreens는 TestJudge의 화면 사례다. 기준 화면은 10x10이고 허용 비율은 0.02다.
func judgeScreens(t *testing.T) {
	shot := func(name string, body []byte) report.Attachment {
		return report.Attachment{Name: name, ContentType: "image/png", Body: body}
	}
	done := func(dots int) report.Attachment { return shot("screen:done", pngBytes(t, picture(10, 10, dots))) }
	screens := func(attachments ...report.Attachment) input {
		in := matching()
		e := expectation()
		e.Screens = []Screen{{"done", 0.02}}
		in.exp["demo-order"] = e
		in.baselines = Baselines{"demo-order": {"done": picture(10, 10, 0)}}
		in.test.Attachments = attachments
		return in
	}

	cases := map[string]struct {
		attachments []report.Attachment
		verdict     Verdict
		reasons     []Reason
	}{
		"screen_same":            {[]report.Attachment{done(0)}, Pass, nil},
		"screen_at_limit":        {[]report.Attachment{done(2)}, NeedsCheck, []Reason{code("screen_diff_small")}},
		"screen_over_limit":      {[]report.Attachment{done(3)}, Fail, []Reason{code("screen_diff")}},
		"screen_size":            {[]report.Attachment{shot("screen:done", pngBytes(t, picture(10, 11, 0)))}, Fail, []Reason{code("screen_diff")}},
		"screen_second_attach":   {[]report.Attachment{done(0), done(3)}, Fail, []Reason{code("screen_diff")}},
		"screen_diff_and_broken": {[]report.Attachment{shot("screen:done", nil), done(3)}, Fail, []Reason{code("screen_diff")}},
		"screen_not_attached":    {[]report.Attachment{shot("done", nil)}, Undecidable, []Reason{code("screen_missing")}},
		"screen_not_png":         {[]report.Attachment{shot("screen:done", []byte("x"))}, Undecidable, []Reason{code("screen_missing")}},
		"screen_small_diff":      {[]report.Attachment{done(1)}, NeedsCheck, []Reason{code("screen_diff_small")}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			check(t, screens(c.attachments...).judge(t), c.verdict, c.reasons...)
		})
	}
	t.Run("screen_no_baseline", func(t *testing.T) {
		in := screens(done(0))
		in.baselines = Baselines{"demo-order": map[string]image.Image{}}
		check(t, in.judge(t), NeedsCheck, code("no_baseline"))
	})
}

func TestJudgeOrdersByTC(t *testing.T) {
	r := report.Report{Tests: []report.Test{{TC: "tc-b", Status: "passed"}, {TC: "tc-a", Status: "passed"}}}
	run := Judge(runID, r, nil, nil, nil, nil)
	if len(run.Results) != 2 || run.Results[0].TC != "tc-a" || run.Results[1].TC != "tc-b" {
		t.Errorf("Judge() = %+v", run)
	}
}

// 데모 서버가 실제로 쓴 로그를 읽어 판정한다.
func TestJudgeReadsDemoLog(t *testing.T) {
	var buf bytes.Buffer
	handler := demo.New(&buf)
	post := func(testID, path, body string) {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("x-test-id", testID)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	post(testID, "/api/cart", `{"item_id":1,"quantity":2}`)
	post(testID, "/api/orders", `{"recipient":"받는 이"}`)
	// 빈 이름의 주문은 422다.
	post("r1.demo-reject.0", "/api/cart", `{"item_id":1,"quantity":1}`)
	post("r1.demo-reject.0", "/api/orders", `{"recipient":""}`)

	path := filepath.Join(t.TempDir(), "server.jsonl")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := serverlog.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	reject := expectation()
	reject.TC = "demo-reject"
	run := Judge(runID, report.Report{Tests: []report.Test{
		{TC: "demo-order", Status: "passed"}, {TC: "demo-reject", Status: "passed"},
	}}, log, nil, map[string]Expectation{"demo-order": expectation(), "demo-reject": reject}, nil)

	check(t, run.Results[0], Pass)
	check(t, run.Results[1], Fail, at("mismatch", 4), at("unexpected_write", 4))
}
