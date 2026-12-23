package runrecord

import (
	"maps"
	"testing"

	"github.com/bot-loop/bot-record/record"
)

func successDraft() Draft {
	return Draft{
		BotVersion: "abc123", Trigger: "human", Name: "demo-shop", PromptVersion: "0123456789ab",
		Provider: "synthetic", RequestModel: "m1", ResponseModel: "m2", InputTokens: 10, OutputTokens: 20,
		Cases: 2, Gaps: 3,
	}
}

func TestDraftSpan(t *testing.T) {
	want := record.Span{
		"bot.id": "ui-qa", "bot.version": "abc123", "bot.trigger": "human", "bot.data_scope": "internal",
		"bot.task_key": "ui-qa/draft/demo-shop", "bot.execution_status": "success",
		"bot.prompt_version": "0123456789ab", "bot.input_source": "external_text",
		"gen_ai.provider.name": "synthetic", "gen_ai.request.model": "m1", "gen_ai.response.model": "m2",
		"gen_ai.usage.input_tokens": int64(10), "gen_ai.usage.output_tokens": int64(20),
		"bot.uiqa.draft_cases": 2, "bot.uiqa.draft_gaps": 3,
	}
	got, err := DraftSpan(successDraft())
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("span %v, %v", got, err)
	}
}

func TestDraftSpanFailedWithoutResponse(t *testing.T) {
	got, err := DraftSpan(Draft{BotVersion: "a", Trigger: "bot", Name: "demo-shop", PromptVersion: "p", FailureReason: "response_invalid"})
	want := record.Span{
		"bot.id": "ui-qa", "bot.version": "a", "bot.trigger": "bot", "bot.data_scope": "internal",
		"bot.task_key": "ui-qa/draft/demo-shop", "bot.execution_status": "failure", "bot.uiqa.reason": "response_invalid",
		"bot.prompt_version": "p", "bot.input_source": "external_text",
		"bot.uiqa.draft_cases": 0, "bot.uiqa.draft_gaps": 0,
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("span %v, %v", got, err)
	}
}

func TestDraftSpanRejects(t *testing.T) {
	for name, change := range map[string]func(*Draft){
		"name":    func(d *Draft) { d.Name = "a/b" },
		"trigger": func(d *Draft) { d.Trigger = "cron" },
		"version": func(d *Draft) { d.BotVersion = "" },
		"tokens":  func(d *Draft) { d.InputTokens = -1 },
	} {
		d := successDraft()
		change(&d)
		if s, err := DraftSpan(d); err == nil {
			t.Errorf("%s: 통과함 %v", name, s)
		}
	}
}
