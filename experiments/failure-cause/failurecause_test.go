package failurecause

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/serverlog"
	"github.com/bot-loop/ui-qa/triage"
)

// 증상마다 제품 버그와 인프라 장애가 있어야 증상만 보고 맞힐 수 없다. 떼어 두는 것도 짝 단위다.
func TestFaultsPaired(t *testing.T) {
	causes, holdout := map[string]map[triage.Cause]bool{}, map[string]bool{}
	for _, f := range Faults {
		if causes[f.Symptom] == nil {
			causes[f.Symptom] = map[triage.Cause]bool{}
			holdout[f.Symptom] = f.Holdout
		}
		causes[f.Symptom][f.Cause] = true
		if holdout[f.Symptom] != f.Holdout {
			t.Errorf("%s: 짝의 한쪽만 떼어 둠", f.Symptom)
		}
	}
	for symptom, c := range causes {
		if !c[triage.Product] || !c[triage.Environment] {
			t.Errorf("%s의 짝이 없음", symptom)
		}
	}
}

func TestPlan(t *testing.T) {
	plan := Plan(Faults, 60, 63)
	if !reflect.DeepEqual(plan, Plan(Faults, 60, 63)) || reflect.DeepEqual(plan, Plan(Faults, 60, 64)) {
		t.Error("seed로 정해지지 않음")
	}
	count, ids := map[triage.Cause]int{}, map[string]bool{}
	for _, c := range plan {
		f, ok := FaultByID(c.Fault)
		if !ok || f.Cause != c.Cause || ids[c.ID] || len(c.ID) != 13 {
			t.Errorf("%+v", c)
		}
		if c.Transient && c.Cause != triage.Environment || c.Preexisting && c.Cause != triage.Product {
			t.Errorf("원인과 맞지 않는 값: %+v", c)
		}
		if c.Point == Order && c.TC != "fc-order" {
			t.Errorf("주문하지 않는 TC: %+v", c)
		}
		ids[c.ID] = true
		count[c.Cause]++
	}
	if count[triage.Product] < 60 || count[triage.Environment] < 60 {
		t.Errorf("%v", count)
	}
}

func sample() Input {
	start := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	return NewInput("c1", judge.Result{TC: "fc-cart", Title: "연필을 담고 장바구니를 본다", StartedAt: start,
		Reasons: []judge.Reason{{Code: "screen_failed", Detail: "Playwright 결과 failed"}}}, report.Test{},
		[]serverlog.Record{{Entry: serverlog.Entry{Time: start.Add(1500 * time.Millisecond), Method: "POST", Path: "/api/cart", Status: 201}}},
		[]Fact{{AtMs: 10, What: "server_process_exited", Detail: "exit status 2"}})
}

func TestPrompt(t *testing.T) {
	in := sample()
	in.Versions = &Versions{Old: []judge.Verdict{judge.Pass}, New: []judge.Verdict{judge.Fail}}
	for c, want := range map[Condition][2]bool{LLMOnly: {false, false}, RulesThenLLM: {true, false}, WithVersions: {true, true}} {
		text, err := Prompt(in, c)
		if err != nil {
			t.Fatal(err)
		}
		evidence := text[len(promptText):]
		if got := [2]bool{strings.Contains(evidence, `"facts"`), strings.Contains(evidence, `"versions"`)}; got != want {
			t.Errorf("%s: 사실과 버전 비교 %v, 기대 %v", c, got, want)
		}
		if strings.Contains(evidence, "2026") || !strings.Contains(evidence, `"at_ms": 1500`) {
			t.Errorf("%s: 절대 시각이 남음:\n%s", c, evidence)
		}
	}
}

func TestLeaks(t *testing.T) {
	if found, err := Leaks(sample()); err != nil || len(found) != 0 {
		t.Fatalf("%v, %v", found, err)
	}
	for name, text := range map[string]string{
		"fault_id": "app-crash", "korean": "인프라 장애", "folder": "experiments/failure-cause",
		"word": "Injected", "local_path": "/Users/someone/a", "token": "ghp_0123456789abcdefgh",
	} {
		t.Run(name, func(t *testing.T) {
			in := sample()
			in.Facts[0].Detail = text
			if found, err := Leaks(in); err != nil || len(found) == 0 {
				t.Errorf("%v, %v", found, err)
			}
			if _, err := Prompt(in, RulesThenLLM); err == nil {
				t.Error("모델에 줄 글이 만들어짐")
			}
		})
	}
}

func TestParseCause(t *testing.T) {
	for raw, want := range map[string]triage.Cause{
		`{"cause":"product","reason":"x"}`:                 triage.Product,
		"```json\n{\"cause\": \"flaky\"}\n```\n":           triage.Flaky,
		`원인은 product입니다`:                                    "",
		`{"cause":"infra"}`:                                "",
		`{"cause":"product"} {"cause":"environment"}`:      "",
		"생각해 보면\n```json\n{\"cause\": \"product\"}\n```": "",
	} {
		if got, err := ParseCause(raw); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", raw, got, err)
		}
	}
}

func answers(cond Condition, causes ...triage.Cause) []Answer {
	var out []Answer
	for i, c := range causes {
		out = append(out, Answer{Case: string(rune('a' + i)), Condition: cond, Try: 1, Cause: c})
	}
	return out
}

func TestEvaluate(t *testing.T) {
	cases := []Case{
		{ID: "a", Fault: "app-crash", Cause: triage.Product}, {ID: "b", Fault: "app-race", Cause: triage.Product},
		{ID: "c", Fault: "app-killed", Cause: triage.Environment}, {ID: "d", Fault: "net-5xx", Cause: triage.Environment},
	}
	list := answers(RulesOnly, triage.Product, triage.Flaky, triage.Environment, triage.Product)
	list = append(list, answers(LLMOnly, triage.Unclassified, triage.Product, triage.Automation, triage.Flaky)...)
	list = append(list, Answer{Case: "a", Condition: LLMOnly, Try: 2, Cause: triage.Product})
	scores, err := Evaluate(cases, list, 1)
	if err != nil {
		t.Fatal(err)
	}
	type counts struct{ miss, block, hit, hold int }
	for cond, want := range map[Condition]counts{RulesOnly: {1, 1, 1, 0}, LLMOnly: {0, 1, 0, 1}} {
		s := scores[cond]
		if got := (counts{s.Miss.N, s.Block.N, s.Hit.N, s.Hold.N}); got != want || s.Miss.Total != 2 || s.Block.Total != 2 || s.Hold.Total != 4 {
			t.Errorf("%s: %+v, 기대 %+v", cond, got, want)
		}
	}
	if u := scores[LLMOnly].Unstead; u.N != 1 || u.Total != 1 {
		t.Errorf("흔들림 %+v", u)
	}
	if _, ok := scores[WithVersions]; ok {
		t.Error("재지 않은 조건이 나옴")
	}
	text := Markdown(cases, scores)
	for _, want := range []string{"| D | 재지 않음 | 재지 않음 |", "| 5xx | net-5xx(떼어 둠) | environment | 1/1 | 0/1 |"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q가 없음:\n%s", want, text)
		}
	}
}

func TestEvaluateRejects(t *testing.T) {
	cases := []Case{{ID: "a", Fault: "app-crash", Cause: triage.Product}, {ID: "b", Fault: "app-killed", Cause: triage.Environment}}
	good := answers(RulesOnly, triage.Product, triage.Environment)
	for name, c := range map[string]struct {
		cases []Case
		list  []Answer
	}{
		"no_cases":      {nil, good},
		"no_answers":    {cases, nil},
		"partial":       {cases, good[:1]},
		"unknown_case":  {cases, append(answers(RulesOnly, triage.Product), Answer{Case: "z", Condition: RulesOnly, Try: 1, Cause: triage.Product})},
		"unknown_cause": {cases, answers(RulesOnly, triage.Product, "infra")},
		"twice":         {cases, append(good, good[0])},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Evaluate(c.cases, c.list, 1); err == nil {
				t.Error("오류가 나야 함")
			}
		})
	}
}

// 한 결함 종류에 몰린 오판은 구간이 넓어야 한다. 사례 단위로 뽑으면 좁게 나온다.
func TestClusteredInterval(t *testing.T) {
	var cases []Case
	for _, f := range []string{"app-crash", "app-hang", "app-race", "app-5xx"} {
		for range 15 {
			cases = append(cases, Case{Fault: f, Cause: triage.Product})
		}
	}
	r := clustered(cases, func(Case) bool { return true }, func(c Case) bool { return c.Fault == "app-race" }, 1)
	if r.N != 15 || r.Total != 60 || r.Low != 0 || r.High < 0.7 {
		t.Errorf("%+v", r)
	}
	if none := clustered(nil, nil, nil, 1); !math.IsNaN(none.Value()) || !strings.Contains(none.String(), "0건") {
		t.Errorf("%+v", none)
	}
}

const decided = `decided: true
max_product_miss: 0.05
max_false_block: 0.2
model: test
judge_command: [cat]
max_calls: 10
expect: expect
per_cause: 60
seed: 63
repeats: 3
version_reruns: 3
`

func TestLoadCriteria(t *testing.T) {
	path := filepath.Join(t.TempDir(), "criteria.yaml")
	read := func(text string) error {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadCriteria(path)
		return err
	}
	if err := read(decided); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{"decided: true", "decided: false"}, {"max_product_miss: 0.05", "max_product_miss:"}, {"max_false_block: 0.2", "max_false_block: 20"},
		{"model: test", `model: ""`}, {"[cat]", "[]"}, {"max_calls: 10", "max_calls: 0"}, {"expect: expect", `expect: ""`},
		{"per_cause: 60", "per_cause: 10"},
	} {
		if err := read(strings.Replace(decided, c[0], c[1], 1)); !errors.Is(err, ErrUndecided) {
			t.Errorf("%s: %v", c[1], err)
		}
	}
	if err := read(decided + "extra: 1\n"); err == nil || errors.Is(err, ErrUndecided) {
		t.Errorf("모르는 필드: %v", err)
	}
}
