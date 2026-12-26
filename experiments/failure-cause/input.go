package failurecause

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/bot-loop/ui-qa/issuedraft"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
)

// Fact는 테스트 밖에서 관찰한 사실이다. 원인을 해석한 말은 넣지 않는다.
type Fact struct {
	AtMs   int64  `json:"at_ms"` // 테스트 시작부터. 시작 전이면 음수
	What   string `json:"what"`
	Detail string `json:"detail,omitempty"`
}

// LogLine은 서버 로그 한 줄이다. 절대 시각은 실행 순서를 드러내 뺀다.
type LogLine struct {
	AtMs   int64  `json:"at_ms"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Event  string `json:"event"`
}

// Input은 판정에 주는 증거다. 결함 이름, 폴더, 실행 순서를 담지 않는다.
type Input struct {
	ID         string         `json:"id"`
	TC         string         `json:"tc"`
	Title      string         `json:"title"`
	Screen     string         `json:"screen_status"`
	DurationMs int64          `json:"duration_ms"`
	Errors     []string       `json:"errors"` // 오류마다 첫 줄
	Reasons    []judge.Reason `json:"reasons"`
	Log        []LogLine      `json:"server_log"`
	Rerun      judge.Verdict  `json:"rerun"`
	Facts      []Fact         `json:"facts,omitempty"`    // C와 D에만 줌
	Versions   *Versions      `json:"versions,omitempty"` // D에만 줌
}

// Versions는 같은 환경에서 이전 버전과 새 버전을 다시 돌린 판정이다.
type Versions struct {
	Old []judge.Verdict `json:"old"`
	New []judge.Verdict `json:"new"`
}

// Condition은 판정 방법이다.
type Condition string

// 비교하는 네 방법.
const (
	RulesOnly    Condition = "A"
	LLMOnly      Condition = "B"
	RulesThenLLM Condition = "C"
	WithVersions Condition = "D"
)

// For는 조건이 볼 수 있는 증거만 남긴다.
func (in Input) For(c Condition) Input {
	if c == LLMOnly {
		in.Facts = nil
	}
	if c != WithVersions {
		in.Versions = nil
	}
	return in
}

// NewInput은 판정과 보고서에서 증거를 만든다.
func NewInput(id string, r judge.Result, t report.Test, log []serverlog.Record, facts []Fact) Input {
	in := Input{
		ID: id, TC: r.TC, Title: r.Title, Screen: r.ScreenStatus, DurationMs: r.DurationMs,
		Errors: t.Errors, Reasons: r.Reasons, Log: []LogLine{}, Facts: facts,
	}
	if in.Errors == nil {
		in.Errors = []string{}
	}
	for _, l := range log {
		in.Log = append(in.Log, LogLine{since(r.StartedAt, l.Time), l.Method, l.Path, l.Status, l.Event})
	}
	return in
}

func since(start, at time.Time) int64 { return at.Sub(start).Milliseconds() }

// hints는 정답을 짐작하게 하는 글자다. 결함 id는 Faults에서 더한다.
var hints = regexp.MustCompile(`(?i)fault|defect|inject|proxy|holdout|failure-cause|failurecause|transient|preexisting|결함|장애|정답`)

// Leaks는 입력에서 걸린 규칙의 이름을 돌려준다. 비어 있어야 모델에 줄 수 있다.
func Leaks(in Input) ([]string, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	found := issuedraft.Scan(string(data))
	if m := hints.Find(data); m != nil {
		found = append(found, "hint:"+string(m))
	}
	for _, f := range Faults {
		if bytes.Contains(data, []byte(f.ID)) {
			found = append(found, "fault:"+f.ID)
		}
	}
	if in.Log == nil || in.Errors == nil {
		return nil, fmt.Errorf("%s: 증거가 비어 있음", in.ID)
	}
	return found, nil
}
