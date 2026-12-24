package issuedraft

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/triage"
)

func environmentInput(hits int) EnvironmentInput {
	in := EnvironmentInput{Week: triage.Week{Year: 2026, Number: 50}, Container: "o/r", Repository: "o/runs"}
	in.Group.Key = "connection_refused"
	for i := range hits {
		in.Group.Hits = append(in.Group.Hits, triage.EnvHit{
			Run: fmt.Sprintf("%d-1", 100+i), TC: "demo-a", Symptom: triage.ConnectionRefused,
			At: time.Date(2026, 12, 8, 0, i, 0, 0, time.UTC),
		})
	}
	return in
}

func TestBuildEnvironment(t *testing.T) {
	d, err := BuildEnvironment(environmentInput(60))
	if err != nil {
		t.Fatal(err)
	}
	if d.Params.DedupeKey != "ui-qa:environment:connection_refused" || len(d.Missing) != 2 ||
		d.Params.Title != "[화면 QA] 연결 거부(connection_refused) 환경 버그 조사" {
		t.Errorf("%+v", d)
	}
	body := string(d.Content)
	for _, want := range []string{
		"원인이 같은지는 확인 전", "횟수: 60번(환경 탓으로 확정 0, 확정 전 60)", "전체 60번 가운데 마지막 50번",
		"[159-1](https://github.com/o/runs/actions/runs/159/attempts/1)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("%q가 없음:\n%s", want, body)
		}
	}
	if strings.Contains(body, "[109-1]") {
		t.Error("상한을 넘은 줄이 있음")
	}
}

func TestBuildEnvironmentCounts(t *testing.T) {
	in := environmentInput(52)
	for i := range in.Group.Hits {
		in.Group.Hits[i].TC = fmt.Sprintf("demo-%02d", i)
	}
	in.Group.Hits[0].Confirmed = true
	d, err := BuildEnvironment(in)
	if err != nil {
		t.Fatal(err)
	}
	body := string(d.Content)
	if !strings.Contains(body, "확정 1, 확정 전 51") || !strings.Contains(body, "TC 52개") ||
		!strings.Contains(body, "`demo-49`, 외 2개\n") {
		t.Error(body)
	}
}

func TestBuildEnvironmentRecurred(t *testing.T) {
	in := environmentInput(2)
	in.Group.Key = "shop-start"
	in.Group.Bug = &triage.EnvBug{ID: "shop-start", Issue: "https://github.com/o/r/issues/3", Note: "준비 전에 요청함",
		FixedAt: in.Group.Hits[0].At}
	d, err := BuildEnvironment(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Params.Title, "재발") || !strings.Contains(string(d.Content), "1번 다시 남") ||
		!strings.Contains(string(d.Content), "issues/3") {
		t.Errorf("%s\n%s", d.Params.Title, d.Content)
	}
}

func TestBuildEnvironmentRejects(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*EnvironmentInput)
		want   error
	}{
		"no_hits":              {func(in *EnvironmentInput) { in.Group.Hits = nil }, ErrInput},
		"container":            {func(in *EnvironmentInput) { in.Container = "o" }, ErrInput},
		"container_long":       {func(in *EnvironmentInput) { in.Container = "o/" + strings.Repeat("a", 200) }, ErrInput},
		"repository":           {func(in *EnvironmentInput) { in.Repository = "o/r/x" }, ErrInput},
		"evidence_ref_space":   {func(in *EnvironmentInput) { in.EvidenceRef = "a b" }, ErrInput},
		"evidence_ref_control": {func(in *EnvironmentInput) { in.EvidenceRef = "a\x00b" }, ErrInput},
		"situation_binary":     {func(in *EnvironmentInput) { in.Situation = "\xff" }, ErrInput},
		"situation_long":       {func(in *EnvironmentInput) { in.Situation = strings.Repeat("a", maxSituation+1) }, ErrInput},
		"local_path":           {func(in *EnvironmentInput) { in.Situation = "/Users/someone/a.log" }, ErrSensitive},
		"token_in_note": {func(in *EnvironmentInput) {
			in.Group.Bug = &triage.EnvBug{ID: "a", Note: "ghp_0123456789abcdefgh"}
		}, ErrSensitive},
	} {
		t.Run(name, func(t *testing.T) {
			in := environmentInput(1)
			c.change(&in)
			if _, err := BuildEnvironment(in); !errors.Is(err, c.want) {
				t.Errorf("%v, 기대 %v", err, c.want)
			}
		})
	}
}

// 모든 증상에 이름과 확인할 것이 있어야 초안이 빈 제목으로 나오지 않는다.
func TestSymptomText(t *testing.T) {
	for _, s := range triage.Symptoms {
		if text := symptomText[s]; text.name == "" || len(text.checks) == 0 {
			t.Errorf("%s의 글이 없음", s)
		}
	}
}
