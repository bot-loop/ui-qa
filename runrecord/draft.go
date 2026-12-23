package runrecord

import (
	"fmt"

	"github.com/bot-loop/bot-record/record"

	"github.com/bot-loop/ui-qa/judge"
)

const (
	attrInputSource = "bot.input_source"
	attrDraftCases  = "bot.uiqa.draft_cases"
	attrDraftGaps   = "bot.uiqa.draft_gaps"
)

// Draft는 TC 초안 생성 한 번의 사실이다.
type Draft struct {
	BotVersion, Trigger, Name             string // Name은 문서 이름
	PromptVersion                         string
	Provider, RequestModel, ResponseModel string
	InputTokens, OutputTokens             int64
	Cases, Gaps                           int
	FailureReason                         string // 비면 성공
}

// DraftSpan은 d를 record.Span으로 만들고 검사한다. 문서와 응답의 글은 넣지 않는다.
// Provider가 비면 응답을 읽지 못한 것으로 보고 gen_ai.* 속성을 넣지 않는다.
func DraftSpan(d Draft) (record.Span, error) {
	if !judge.ValidID(d.Name) {
		return nil, fmt.Errorf("문서 이름 형식 오류: %q", d.Name)
	}
	s := record.Span{
		record.BotID:           botID,
		record.BotVersion:      d.BotVersion,
		record.Trigger:         d.Trigger,
		record.DataScope:       "internal",
		record.TaskKey:         botID + "/draft/" + d.Name,
		record.ExecutionStatus: "success",
		record.PromptVersion:   d.PromptVersion,
		attrInputSource:        "external_text",
		attrDraftCases:         d.Cases,
		attrDraftGaps:          d.Gaps,
	}
	if d.FailureReason != "" {
		s[record.ExecutionStatus] = "failure"
		s[attrReason] = d.FailureReason
	}
	if d.Provider != "" {
		s[record.ProviderName] = d.Provider
		s[record.InputTokens] = d.InputTokens
		s[record.OutputTokens] = d.OutputTokens
		if d.RequestModel != "" {
			s[record.RequestModel] = d.RequestModel
		}
		if d.ResponseModel != "" {
			s[record.ResponseModel] = d.ResponseModel
		}
	}
	if err := s.Validate(nil); err != nil {
		return nil, err
	}
	return s, nil
}
