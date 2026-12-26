package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
	"github.com/bot-loop/ui-qa/triage"
)

// 바꾼 프롬프트로 빌드하고 파일만 되돌리면 실행 파일과 커밋이 다르다. 여기서는 커밋 쪽을 바꿔 같은 상태를 만든다.
func TestPromptMustMatchCommit(t *testing.T) {
	script, called := fakeModel(t, answerProduct)
	inRepo(t, decided(18, script))
	commit(t, promptPath, failurecause.PromptTemplate()+"커밋에만 있는 줄\n")
	dir := collected(t, 2, some(1, 1))
	if err := run(t.Context(), []string{"ask", "--out", dir}, io.Discard); !errors.Is(err, errPrompt) || called() != 0 {
		t.Errorf("ask: %v, 모델을 %d번 부름", err, called())
	}
	if err := run(t.Context(), []string{"run", "--out", "out/new"}, io.Discard); !errors.Is(err, errPrompt) {
		t.Errorf("run: %v", err)
	}
	if _, err := os.Stat("out/new"); !errors.Is(err, os.ErrNotExist) {
		t.Error("폴더가 생김")
	}
}

// 호출 기록을 지워도 상한이 처음부터 다시 시작되지 않는다.
func TestRejectsUnrecordedAnswers(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, dir string){
		"deleted": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "calls.jsonl")); err != nil {
				t.Fatal(err)
			}
		},
		// 실패한 호출의 기록이 남아 수는 맞아도 답의 호출 기록이 없으면 거부한다.
		"replaced": func(t *testing.T, dir string) {
			path := filepath.Join(dir, "calls.jsonl")
			calls, err := load[call](path)
			if err != nil {
				t.Fatal(err)
			}
			write(t, path, "")
			for range calls {
				if err := appendJSON(path, calls[0]); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			// 열째 호출만 실패해 답 9개와 호출 기록 10줄이 남는다.
			script, called := fakeModel(t, `[ "$(grep -c x COUNT)" -ne 10 ] || exit 1; `+answerProduct)
			inRepo(t, decided(19, script))
			dir := collected(t, 2, some(1, 1))
			if err := ask(t.Context(), dir, io.Discard); err == nil || called() != 10 {
				t.Fatalf("%v, 모델을 %d번 부름", err, called())
			}
			damage(t, dir)
			if err := ask(t.Context(), dir, io.Discard); !errors.Is(err, errUnrecorded) || called() != 10 {
				t.Errorf("ask: %v, 모델을 %d번 부름", err, called())
			}
			var out strings.Builder
			if err := score(t.Context(), dir, &out); !errors.Is(err, errUnrecorded) || out.Len() != 0 {
				t.Errorf("score: %v\n%s", err, out.String())
			}
		})
	}
}

// fakeGather는 모든 사례가 처음에 실패한 것으로 만든다. then은 증거를 돌려주기 직전에 부른다.
func fakeGather(then func()) gatherer {
	return func(c failurecause.Case) (*failurecause.Input, failurecause.Answer, int, error) {
		if then != nil {
			then()
		}
		in := failurecause.Input{ID: c.ID, TC: "fc-cart", Errors: []string{}, Log: []failurecause.LogLine{}}
		return &in, failurecause.Answer{Case: c.ID, Condition: failurecause.RulesOnly, Try: 1, Cause: triage.Product}, 0, nil
	}
}

// 조건 A의 답을 쓰고 정답을 쓰기 전에 끊긴 폴더에서 이어 모은다. 쓰다 만 줄도 버린다.
func TestGatherResumesAfterInterrupt(t *testing.T) {
	for name, torn := range map[string]map[string]string{
		"before_truth": nil,
		"torn_truth":   {"truth.jsonl": `{"id":"e0","fau`},
		"torn_answer":  {"answers.jsonl": `{"case":"e0","cond`},
		"torn_unfail":  {"unfailed.jsonl": `{"case":"e0"`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			plan := some(1, 1)
			if err := gatherAll(dir, plan[:1], fakeGather(nil), io.Discard); err != nil {
				t.Fatal(err)
			}
			answers := filepath.Join(dir, "answers.jsonl")
			// 모델의 답은 정답이 없어도 지우지 않는다. 호출 비용을 들인 기록이다.
			model := failurecause.Answer{Case: "gone", Condition: failurecause.LLMOnly, Try: 1, Cause: triage.Product}
			orphan := failurecause.Answer{Case: "e0", Condition: failurecause.RulesOnly, Try: 1, Cause: triage.Flaky}
			if err := errors.Join(appendJSON(answers, model), appendJSON(answers, orphan)); err != nil {
				t.Fatal(err)
			}
			for file, text := range torn {
				f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteString(text)
				if err := errors.Join(err, f.Close()); err != nil {
					t.Fatal(err)
				}
			}
			if err := gatherAll(dir, plan, fakeGather(nil), io.Discard); err != nil {
				t.Fatal(err)
			}
			cases, err := load[failurecause.Case](filepath.Join(dir, "truth.jsonl"))
			if err != nil || len(cases) != 2 {
				t.Fatalf("사례 %v, %v", cases, err)
			}
			got, err := load[failurecause.Answer](answers)
			if err != nil || len(got) != 3 || got[1] != model || got[2].Case != "e0" || got[2].Cause != triage.Product {
				t.Errorf("답 %+v, %v", got, err)
			}
			if _, err := load[unfailed](filepath.Join(dir, "unfailed.jsonl")); err != nil {
				t.Error(err)
			}
		})
	}
}

// 증거나 조건 A의 답을 쓰지 못하면 정답을 남기지 않는다.
func TestGatherWritesTruthLast(t *testing.T) {
	for _, blocked := range []string{"inputs", "answers.jsonl"} {
		t.Run(blocked, func(t *testing.T) {
			dir := t.TempDir()
			block := func() {
				path := filepath.Join(dir, blocked)
				if blocked == "inputs" {
					write(t, path, "폴더 자리의 파일")
				} else if err := os.Mkdir(path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := gatherAll(dir, some(1, 0), fakeGather(block), io.Discard); err == nil {
				t.Fatal("쓰지 못했는데 오류가 없음")
			}
			if _, err := os.Stat(filepath.Join(dir, "truth.jsonl")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("정답이 남음: %v", err)
			}
		})
	}
}

// 모델 명령은 정한 이름과 기준에 적은 이름만 받는다. GitHub 토큰은 적어도 받지 않는다.
func TestAskEnv(t *testing.T) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "FC_LISTED", "FC_OTHER"} {
		t.Setenv(name, "secret-"+name)
	}
	script, _ := fakeModel(t, `echo "{\"cause\":\"product\",\"env\":\"$FC_LISTED|$FC_OTHER|$GH_TOKEN|$GITHUB_TOKEN|${PATH:+path}|${HOME:+home}\"}"`)
	inRepo(t, decided(18, script)+"judge_env: [FC_LISTED, GH_TOKEN, GITHUB_TOKEN]\n")
	dir := collected(t, 2, some(1, 1))
	if err := ask(t.Context(), dir, io.Discard); err != nil {
		t.Fatal(err)
	}
	answers, err := load[failurecause.Answer](filepath.Join(dir, "answers.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if got := answers[len(answers)-1].Raw; !strings.Contains(got, `"env":"secret-FC_LISTED||||path|home"`) {
		t.Errorf("%s", got)
	}
}
