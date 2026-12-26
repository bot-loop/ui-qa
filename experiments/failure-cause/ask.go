package failurecause

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bot-loop/ui-qa/triage"
)

//go:embed prompt.md
var promptText string

// PromptTemplate는 실행 파일에 든 prompt.md다.
func PromptTemplate() string { return promptText }

// Prompt는 조건에 맞는 증거를 붙인 글이다. 정답을 짐작할 글자가 있으면 오류다.
func Prompt(in Input, c Condition) (string, error) {
	in = in.For(c)
	leaks, err := Leaks(in)
	if err != nil {
		return "", err
	}
	if len(leaks) > 0 {
		return "", fmt.Errorf("%s: 입력에 넣을 수 없는 값: %s", in.ID, strings.Join(leaks, ", "))
	}
	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return "", err
	}
	return promptText + "\n" + string(data) + "\n", nil
}

// Answer는 판정 하나다.
type Answer struct {
	Case      string       `json:"case"`
	Condition Condition    `json:"condition"`
	Try       int          `json:"try"` // 1부터. 지표에는 1만 씀
	Cause     triage.Cause `json:"cause"`
	Raw       string       `json:"raw,omitempty"` // 모델의 응답 원문
	// Invalid면 형식이 틀린 응답이다. 판정 보류로 센다.
	Invalid bool  `json:"invalid,omitempty"`
	TookMs  int64 `json:"took_ms,omitempty"`
}

// ParseCause는 응답에서 원인을 읽는다. JSON 앞뒤의 코드 울타리만 허용한다.
func ParseCause(raw string) (triage.Cause, error) {
	text := strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(text, "```"); ok {
		rest = strings.TrimPrefix(rest, "json")
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "```"))
	}
	var answer struct {
		Cause triage.Cause `json:"cause"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return "", err
	}
	if !slices.Contains(triage.Causes, answer.Cause) {
		return "", errors.New("모르는 원인")
	}
	return answer.Cause, nil
}
