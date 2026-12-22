package mutate

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

var (
	added = judge.Event{Method: "POST", Path: "/api/cart", Status: 201, Event: "cart.item_added"}
	order = judge.Event{Method: "POST", Path: "/api/orders", Status: 201, Event: "order.submitted"}
)

func records(events ...judge.Event) []serverlog.Record {
	var out []serverlog.Record
	for i, e := range events {
		out = append(out, serverlog.Record{Line: i + 1, Entry: serverlog.Entry{
			TestID: "r1.demo.0", Method: e.Method, Path: e.Path, Status: e.Status, Event: e.Event}})
	}
	return out
}

func expectation(ordered bool, events ...judge.Event) map[string]judge.Expectation {
	return map[string]judge.Expectation{"demo": {TC: "demo", Ordered: ordered, Events: events}}
}

func passed(attachments ...report.Attachment) report.Report {
	return report.Report{Tests: []report.Test{{TC: "demo", Status: "passed", Attachments: attachments}}}
}

// screen은 흰 바탕의 왼쪽 위에 검은 픽셀 black개가 있는 100×10 화면이다.
func screen(black int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 10))
	for i := range 1000 {
		c := color.NRGBA{255, 255, 255, 255}
		if i < black {
			c = color.NRGBA{0, 0, 0, 255}
		}
		img.SetNRGBA(i%100, i/100, c)
	}
	return img
}

func attachment(t *testing.T, img image.Image) report.Attachment {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return report.Attachment{Name: "screen:done", Body: b.Bytes()}
}

// withScreen은 검은 픽셀 black개인 화면이 기준이자 첨부인 측정 입력이다. 허용 비율은 0.01이다.
func withScreen(t *testing.T, black int) (report.Report, map[string]judge.Expectation, judge.Baselines) {
	t.Helper()
	exp := expectation(true, added)
	e := exp["demo"]
	e.Screens = []judge.Screen{{Name: "done", MaxDiffRatio: 0.01}}
	exp["demo"] = e
	return passed(attachment(t, screen(black))), exp, judge.Baselines{"demo": {"done": screen(black)}}
}

func measure(t *testing.T, r report.Report, log []serverlog.Record, exp map[string]judge.Expectation,
	baselines judge.Baselines) Report {
	t.Helper()
	got, err := Measure("r1", r, log, exp, baselines)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// rows는 결과를 "뒤집기 대상 결과" 줄로 만든다.
func rows(r Report, operators ...string) []string {
	var out []string
	for _, row := range r.Rows {
		if len(operators) == 0 || slices.Contains(operators, row.Operator) {
			out = append(out, row.Operator+" "+row.Target+" "+string(row.Outcome))
		}
	}
	return out
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("결과 %#v, 기대 %#v", got, want)
	}
}

func TestMeasureOperators(t *testing.T) {
	got := measure(t, passed(), records(added), expectation(true, added), nil)
	var changes []string
	for _, row := range got.Rows {
		changes = append(changes, strings.Join([]string{row.Operator, row.Target, row.Before, row.After,
			string(row.Outcome), string(row.Verdict), strconv.FormatBool(len(row.Codes) > 0)}, " "))
	}
	equal(t, changes, []string{
		"event_method events[0] POST GET detected fail true",
		"event_path events[0] /api/cart /uiqa-mutated/api/cart detected fail true",
		"event_status events[0] 201 500 detected fail true",
		"event_name events[0] cart.item_added cart.item_added_mutated detected fail true",
	})
	equal(t, got.Unordered, []string{})
	equal(t, got.Unmeasured, []Unmeasured{})

	get := judge.Event{Method: "GET", Path: "/x", Status: 422, Event: "x.rejected"}
	got = measure(t, passed(), records(get), expectation(true, get), nil)
	equal(t, []string{got.Rows[0].After, got.Rows[2].After}, []string{"POST", "200"})
}

func TestMeasure(t *testing.T) {
	t.Run("swapped_neighbors", func(t *testing.T) {
		got := measure(t, passed(), records(added, order), expectation(true, added, order), nil)
		equal(t, rows(got, "event_order"), []string{"event_order events[0..1] detected"})
		equal(t, got.Rows[len(got.Rows)-1].After, order.String()+", "+added.String())
	})
	t.Run("identical_neighbors", func(t *testing.T) {
		got := measure(t, passed(), records(added, added), expectation(true, added, added), nil)
		equal(t, rows(got, "event_order"), []string(nil))
		equal(t, len(got.Rows), 8)
	})
	t.Run("unordered", func(t *testing.T) {
		got := measure(t, passed(), records(added, order), expectation(false, added, order), nil)
		equal(t, rows(got, "event_order"), []string(nil))
		equal(t, got.Unordered, []string{"demo"})
	})
	t.Run("baseline_failed", func(t *testing.T) {
		got := measure(t, passed(), records(added), expectation(true, order), nil)
		equal(t, got.Rows, []Row{})
		equal(t, got.Unmeasured, []Unmeasured{{"demo", judge.Fail}})
	})
	t.Run("no_expectation", func(t *testing.T) {
		got := measure(t, passed(), records(added), nil, nil)
		equal(t, got.Unmeasured, []Unmeasured{{"demo", judge.NeedsCheck}})
	})
	// 빈 화면과의 차이 0.5%는 허용 비율 안이라 needs_check다.
	t.Run("blank_screen_survives", func(t *testing.T) {
		r, exp, baselines := withScreen(t, 5)
		got := measure(t, r, records(added), exp, baselines)
		equal(t, rows(got, "screen_invert", "screen_blank"), []string{
			"screen_invert screens[done] detected", "screen_blank screens[done] survived"})
		last := got.Rows[len(got.Rows)-1]
		equal(t, []any{last.Verdict, last.After}, []any{judge.NeedsCheck, "단색 #ffffff 화면"})
	})
	t.Run("blank_screen_detected", func(t *testing.T) {
		r, exp, baselines := withScreen(t, 20)
		got := measure(t, r, records(added), exp, baselines)
		equal(t, rows(got, "screen_blank"), []string{"screen_blank screens[done] detected"})
	})
	t.Run("uniform_screen", func(t *testing.T) {
		r, exp, baselines := withScreen(t, 0)
		got := measure(t, r, records(added), exp, baselines)
		equal(t, rows(got, "screen_invert", "screen_blank"), []string{"screen_invert screens[done] detected"})
	})
}

func TestMeasureRestoresOriginal(t *testing.T) {
	r, exp, baselines := withScreen(t, 5)
	e := exp["demo"]
	e.Events = []judge.Event{added, order}
	exp["demo"] = e
	got := measure(t, r, records(added, order), exp, baselines)
	if len(got.Rows) == 0 {
		t.Fatal("뒤집은 것이 없음")
	}
	equal(t, exp["demo"].Events, []judge.Event{added, order})
	equal(t, baselines["demo"]["done"], screen(5))
}

func TestOutcome(t *testing.T) {
	for verdict, want := range map[judge.Verdict]Outcome{
		judge.Fail: Detected, judge.Pass: Survived, judge.NeedsCheck: Survived, judge.Undecidable: Undecidable,
	} {
		if got := outcome(verdict); got != want {
			t.Errorf("%s: %s, 기대 %s", verdict, got, want)
		}
	}
}
