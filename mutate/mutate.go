// Package mutate는 기대값을 하나씩 뒤집어 다시 판정하고 뒤집어도 통과하는 것을 찾는다.
// 뒤집은 값은 메모리의 사본에만 있다. 계약은 docs/design/v0.2.md의 #12 절.
package mutate

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

// Outcome은 뒤집은 값 하나의 결과다.
type Outcome string

// Survived는 뒤집어도 실패하지 않은 것이고 약한 기대값으로 보고한다.
const (
	Detected    Outcome = "detected"
	Survived    Outcome = "survived"
	Undecidable Outcome = "undecidable"
)

// Row는 뒤집은 값 하나와 그때의 판정이다.
type Row struct {
	TC       string        `json:"tc"`
	Operator string        `json:"operator"`
	Target   string        `json:"target"` // events[0], events[0..1], screens[order-done]
	Before   string        `json:"before"`
	After    string        `json:"after"`
	Outcome  Outcome       `json:"outcome"`
	Verdict  judge.Verdict `json:"verdict"`
	Codes    []string      `json:"codes"` // 이유 코드
}

// Unmeasured는 원래 기대값으로 통과하지 않아 재지 않은 TC다.
type Unmeasured struct {
	TC      string        `json:"tc"`
	Verdict judge.Verdict `json:"verdict"`
}

// Report는 실행 하나의 측정 결과다.
type Report struct {
	RunID      string       `json:"run_id"`
	Rows       []Row        `json:"rows"`
	Unordered  []string     `json:"unordered"`
	Unmeasured []Unmeasured `json:"unmeasured"`
}

// mutant는 값 하나를 뒤집은 기대값과 기준 화면이다.
type mutant struct {
	operator, target, before, after string
	expectation                     judge.Expectation
	screens                         map[string]image.Image
}

// Measure는 원래 기대값으로 통과한 TC마다 값을 하나씩 뒤집어 같은 보고서와 로그로 다시 판정한다.
// 파일을 읽거나 쓰지 않는다.
func Measure(runID string, r report.Report, log []serverlog.Record, exp map[string]judge.Expectation,
	baselines judge.Baselines) (Report, error) {
	out := Report{RunID: runID, Rows: []Row{}, Unordered: []string{}, Unmeasured: []Unmeasured{}}
	original := judge.Judge(runID, r, log, nil, exp, baselines)
	tests := map[string]report.Test{}
	for _, t := range r.Tests {
		tests[t.TC] = t
	}
	for _, result := range original.Results {
		tc := result.TC
		if result.Verdict != judge.Pass {
			out.Unmeasured = append(out.Unmeasured, Unmeasured{tc, result.Verdict})
			continue
		}
		e := exp[tc]
		if !e.Ordered {
			out.Unordered = append(out.Unordered, tc)
		}
		one := report.Report{Tests: []report.Test{tests[tc]}}
		for _, m := range mutants(e, baselines[tc]) {
			got := judge.Judge(runID, one, log, nil,
				map[string]judge.Expectation{tc: m.expectation}, judge.Baselines{tc: m.screens}).Results[0]
			row := Row{TC: tc, Operator: m.operator, Target: m.target, Before: m.before, After: m.after,
				Outcome: outcome(got.Verdict), Verdict: got.Verdict, Codes: []string{}}
			for _, reason := range got.Reasons {
				row.Codes = append(row.Codes, reason.Code)
			}
			out.Rows = append(out.Rows, row)
		}
	}
	// 뒤집은 값이 입력에 남았으면 앞의 결과를 믿을 수 없다.
	if !reflect.DeepEqual(original, judge.Judge(runID, r, log, nil, exp, baselines)) {
		return Report{}, errors.New("원래 기대값의 판정이 측정 전과 다름")
	}
	return out, nil
}

func outcome(v judge.Verdict) Outcome {
	switch v {
	case judge.Fail:
		return Detected
	case judge.Undecidable:
		return Undecidable
	default:
		return Survived
	}
}

// mutants는 기대값 하나에서 만들 수 있는 뒤집기 전부다. 원래와 같아지는 것은 만들지 않는다.
func mutants(e judge.Expectation, screens map[string]image.Image) []mutant {
	var out []mutant
	event := func(operator string, i int, before, after string, change func(*judge.Event)) {
		m := e
		m.Events = slices.Clone(e.Events)
		change(&m.Events[i])
		out = append(out, mutant{operator, fmt.Sprintf("events[%d]", i), before, after, m, screens})
	}
	for i, v := range e.Events {
		method := http.MethodGet
		if v.Method == http.MethodGet {
			method = http.MethodPost
		}
		event("event_method", i, v.Method, method, func(x *judge.Event) { x.Method = method })
		path := "/uiqa-mutated" + v.Path
		event("event_path", i, v.Path, path, func(x *judge.Event) { x.Path = path })
		status := http.StatusOK
		if v.Status < http.StatusBadRequest {
			status = http.StatusInternalServerError
		}
		event("event_status", i, strconv.Itoa(v.Status), strconv.Itoa(status), func(x *judge.Event) { x.Status = status })
		name := v.Event + "_mutated"
		event("event_name", i, v.Event, name, func(x *judge.Event) { x.Event = name })
	}
	if e.Ordered {
		for i := 0; i+1 < len(e.Events); i++ {
			a, b := e.Events[i], e.Events[i+1]
			if a == b {
				continue
			}
			m := e
			m.Events = slices.Clone(e.Events)
			m.Events[i], m.Events[i+1] = b, a
			out = append(out, mutant{"event_order", fmt.Sprintf("events[%d..%d]", i, i+1),
				a.String() + ", " + b.String(), b.String() + ", " + a.String(), m, screens})
		}
	}
	for _, s := range e.Screens {
		baseline := screens[s.Name]
		screen := func(operator, after string, img image.Image) {
			// 한 색인 화면은 비워도 같다.
			if samePixels(baseline, img) {
				return
			}
			changed := maps.Clone(screens)
			changed[s.Name] = img
			out = append(out, mutant{operator, "screens[" + s.Name + "]", "기준 화면", after, e, changed})
		}
		screen("screen_invert", "색을 뒤집은 화면", invert(baseline))
		filled, hex := blank(baseline)
		screen("screen_blank", "단색 "+hex+" 화면", filled)
	}
	return out
}
