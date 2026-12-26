package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/triage"
)

const undecided = "decided: false\nper_cause: 60\nseed: 63\nrepeats: 3\nversion_reruns: 3\n"

func decided(maxCalls int, command string) string {
	return fmt.Sprintf(`decided: true
max_product_miss: 0.5
max_false_block: 0.5
model: fake
judge_command: [sh, %s]
max_calls: %d
expect: expect
per_cause: 60
seed: 63
repeats: 3
version_reruns: 3
`, command, maxCalls)
}

func git(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := writeFile(path, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, path, text string) {
	t.Helper()
	write(t, path, text)
	git(t, "add", path)
	git(t, "commit", "-q", "-m", "x")
}

// inRepo는 기준과 실행 파일에 든 프롬프트를 커밋한 임시 저장소로 옮긴다.
func inRepo(t *testing.T, criteria string) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.invalid")
	}
	git(t, "init", "-q")
	write(t, ".gitignore", "/out/\n")
	git(t, "add", ".gitignore")
	write(t, promptPath, failurecause.PromptTemplate())
	git(t, "add", promptPath)
	commit(t, criteriaPath, criteria)
}

// collected는 지금 커밋에서 사례를 모두 모은 폴더를 만든다.
func collected(t *testing.T, planned int, cases []failurecause.Case) string {
	t.Helper()
	dir := filepath.Join("out", "x")
	m := meta{Cases: planned}
	var err error
	if m.CriteriaCommit, m.Commit, err = committed(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := sameMeta(filepath.Join(dir, "meta.json"), m); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		in, err := json.Marshal(failurecause.Input{ID: c.ID, TC: "fc-cart", Errors: []string{}, Log: []failurecause.LogLine{}})
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "inputs", c.ID+".json"), string(in))
		answer := failurecause.Answer{Case: c.ID, Condition: failurecause.RulesOnly, Try: 1, Cause: c.Cause}
		if err := errors.Join(appendJSON(filepath.Join(dir, "answers.jsonl"), answer),
			appendJSON(filepath.Join(dir, "truth.jsonl"), c)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func some(product, environment int) []failurecause.Case {
	var out []failurecause.Case
	for i := range product {
		out = append(out, failurecause.Case{ID: fmt.Sprintf("p%d", i), Fault: "app-hang", Cause: triage.Product})
	}
	for i := range environment {
		out = append(out, failurecause.Case{ID: fmt.Sprintf("e%d", i), Fault: "net-delay", Cause: triage.Environment})
	}
	return out
}

// fakeModel은 불릴 때마다 센 다음 body를 실행하는 가짜 모델 명령이다.
func fakeModel(t *testing.T, body string) (script string, called func() int) {
	t.Helper()
	dir := t.TempDir()
	script, count := filepath.Join(dir, "model.sh"), filepath.Join(dir, "count")
	write(t, script, "cat >/dev/null\necho x >> '"+count+"'\n"+strings.ReplaceAll(body, "COUNT", "'"+count+"'")+"\n")
	return script, func() int {
		data, err := os.ReadFile(count)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.Count(string(data), "x")
	}
}

const answerProduct = `echo '{"cause":"product"}'`

// 사람이 기준을 정하지 않으면 증거를 모으거나 모델을 부르지 못한다.
func TestUndecidedCriteriaBlocks(t *testing.T) {
	inRepo(t, undecided)
	for _, name := range []string{"run", "ask", "score"} {
		out := filepath.Join("out", name)
		if err := run(t.Context(), []string{name, "--out", out}, io.Discard); !errors.Is(err, failurecause.ErrUndecided) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: 폴더가 생김", name)
		}
	}
}

func TestRunRejectsUncommitted(t *testing.T) {
	inRepo(t, decided(18, "none"))
	write(t, "prompt.md", "커밋하지 않은 프롬프트")
	if err := run(t.Context(), []string{"run", "--out", "out/x"}, io.Discard); !errors.Is(err, errDirty) {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat("out/x"); !errors.Is(err, os.ErrNotExist) {
		t.Error("폴더가 생김")
	}
}

// 모은 뒤에 무엇이든 바뀌면 모델을 부르기 전에 멈춘다.
func TestAskRejectsChanges(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, dir, script string)
		want   error
	}{
		"uncommitted": {func(t *testing.T, _, _ string) { write(t, "prompt.md", "x") }, errDirty},
		"commit":      {func(t *testing.T, _, _ string) { commit(t, "prompt.md", "x") }, errChanged},
		"criteria":    {func(t *testing.T, _, script string) { commit(t, criteriaPath, decided(99, script)) }, errChanged},
		"no_meta": {func(t *testing.T, dir, _ string) {
			if err := os.Remove(filepath.Join(dir, "meta.json")); err != nil {
				t.Fatal(err)
			}
		}, os.ErrNotExist},
	} {
		t.Run(name, func(t *testing.T) {
			script, called := fakeModel(t, answerProduct)
			inRepo(t, decided(18, script))
			dir := collected(t, 2, some(1, 1))
			c.change(t, dir, script)
			if err := ask(t.Context(), dir, io.Discard); !errors.Is(err, c.want) {
				t.Errorf("%v, 기대 %v", err, c.want)
			}
			if n := called(); n != 0 {
				t.Errorf("모델을 %d번 부름", n)
			}
		})
	}
}

// 사례 2건, 조건 3개, 3번이면 18번이다.
func TestAskMaxCalls(t *testing.T) {
	t.Run("over", func(t *testing.T) {
		script, called := fakeModel(t, answerProduct)
		inRepo(t, decided(17, script))
		if err := ask(t.Context(), collected(t, 2, some(1, 1)), io.Discard); !errors.Is(err, errMaxCalls) || called() != 0 {
			t.Errorf("%v, 모델을 %d번 부름", err, called())
		}
	})
	t.Run("failures_count", func(t *testing.T) {
		script, called := fakeModel(t, "exit 1")
		inRepo(t, decided(20, script))
		dir := collected(t, 2, some(1, 1))
		var err error
		for range 25 {
			if err = ask(t.Context(), dir, io.Discard); err == nil {
				t.Fatal("실패한 명령인데 오류가 없음")
			}
		}
		// 3번 실패하면 남은 18번을 더해 상한 20번을 넘는다.
		if !errors.Is(err, errMaxCalls) || called() != 3 {
			t.Errorf("%v, 모델을 %d번 부름", err, called())
		}
	})
	t.Run("resume", func(t *testing.T) {
		// 다섯째 호출만 실패한다.
		script, called := fakeModel(t, `[ "$(grep -c x COUNT)" -ne 5 ] || exit 1; `+answerProduct)
		inRepo(t, decided(19, script))
		dir := collected(t, 2, some(1, 1))
		if err := ask(t.Context(), dir, io.Discard); err == nil || called() != 5 {
			t.Fatalf("%v, 모델을 %d번 부름", err, called())
		}
		for range 2 { // 모두 답한 뒤에 다시 불러도 오류가 아니다
			if err := ask(t.Context(), dir, io.Discard); err != nil || called() != 19 {
				t.Fatalf("%v, 모델을 %d번 부름", err, called())
			}
		}
		answers, err := load[failurecause.Answer](filepath.Join(dir, "answers.jsonl"))
		if err != nil || len(answers) != 2+18 {
			t.Errorf("답 %d개, %v", len(answers), err)
		}
	})
}

// 모델 명령은 GitHub 토큰을 받지 않고, 앞 호출이 남긴 파일도 없는 폴더에서 돈다.
func TestAskModelIsolated(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret")
	t.Setenv("GITHUB_TOKEN", "secret")
	for range 2 {
		got, err := askModel(t.Context(), []string{"sh", "-c", `cat; echo "|$GH_TOKEN|$GITHUB_TOKEN|$(ls -A)|"; touch left`}, nil, "글")
		if err != nil || got != "글||||\n" {
			t.Errorf("%q, %v", got, err)
		}
	}
}

func TestFinished(t *testing.T) {
	skipped := []unfailed{{"dropped", "app-race", maxTries, true}, {"retried", "app-race", 2, false}}
	for id, want := range map[string]bool{"p0": true, "dropped": true, "retried": false, "new": false} {
		if got := finished(id, some(1, 0), skipped); got != want {
			t.Errorf("%s: %v", id, got)
		}
	}
}

func TestScoreNeedsFullSample(t *testing.T) {
	drop := func(n int) []unfailed {
		var out []unfailed
		for i := range n {
			out = append(out, unfailed{fmt.Sprintf("d%d", i), "app-race", maxTries, true})
		}
		return out
	}
	for name, c := range map[string]struct {
		planned              int
		product, environment int
		skipped              []unfailed
		want                 string // 비면 판정이 나와야 함
	}{
		"full":           {120, 60, 60, nil, ""},
		"retried":        {120, 60, 60, []unfailed{{"p0", "app-race", 3, false}}, ""},
		"dropped_enough": {122, 60, 60, drop(2), ""},
		"tiny":           {120, 1, 1, nil, "계획 120건 가운데 2건만 실행함"},
		"unfinished":     {127, 60, 60, nil, "계획 127건 가운데 120건만 실행함"},
		"dropped_short":  {120, 59, 60, drop(1), "product 59건(기준 60건)"},
		"environment":    {120, 61, 59, nil, "environment 59건(기준 60건)"},
	} {
		t.Run(name, func(t *testing.T) {
			inRepo(t, decided(1, "none"))
			dir := collected(t, c.planned, some(c.product, c.environment))
			runs := 0
			for _, u := range c.skipped {
				runs += u.Runs
				if err := appendJSON(filepath.Join(dir, "unfailed.jsonl"), u); err != nil {
					t.Fatal(err)
				}
			}
			var out strings.Builder
			if err := score(t.Context(), dir, &out); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if judged := strings.Contains(text, "- A: 충족"); judged != (c.want == "") || !strings.Contains(text, c.want) {
				t.Errorf("기대 %q:\n%s", c.want, text)
			}
			if want := fmt.Sprintf("app-race: 실패하지 않아 뺀 실행 %d번", runs); runs > 0 && !strings.Contains(text, want) {
				t.Errorf("%q가 없음:\n%s", want, text)
			}
		})
	}
}

// 결과를 본 뒤 허용값을 고치면 커밋했든 아니든 판정하지 않는다.
func TestScoreRejectsChangedCriteria(t *testing.T) {
	for name, change := range map[string]func(*testing.T, string, string){"uncommitted": write, "committed": commit} {
		t.Run(name, func(t *testing.T) {
			inRepo(t, decided(1, "none"))
			dir := collected(t, 120, some(60, 60))
			commit(t, "report.md", "기준이 아닌 파일은 바뀌어도 됨")
			if err := score(t.Context(), dir, io.Discard); err != nil {
				t.Fatal(err)
			}
			change(t, criteriaPath, strings.Replace(decided(1, "none"), "max_product_miss: 0.5", "max_product_miss: 0.9", 1))
			if err := score(t.Context(), dir, io.Discard); !errors.Is(err, errChanged) {
				t.Errorf("%v", err)
			}
		})
	}
}

// 결함이 없어도 실패하는 환경에서는 결함을 확인한 것으로 보지 않는다. Pod도 결함을 빼고 띄워 본다.
func TestCheckNeedsHealthyBaseline(t *testing.T) {
	for _, kind := range []bool{false, true} {
		t.Run(fmt.Sprintf("kind=%v", kind), func(t *testing.T) {
			check := func(broken bool) (string, error) {
				var out strings.Builder
				healthy := map[string]bool{}
				err := checkFaults("", kind, &out, func(c failurecause.Case, faulty bool) (outcome, error) {
					o := outcome{result: judge.Result{Verdict: judge.NeedsCheck}}
					if s := setupFor(c, faulty, faulty); s.Defect == "" && s.Fault == "" {
						f, _ := failurecause.FaultByID(c.Fault)
						if f.Kind != kind {
							t.Errorf("다른 환경에서 확인함: %+v", c)
						}
						healthy[c.TC] = true
						if broken {
							o.result.Verdict = judge.Fail
						}
						return o, nil
					}
					o.result.Verdict = judge.Fail
					return o, nil
				})
				if len(healthy) != 3 {
					t.Errorf("결함 없이 확인한 TC: %v", healthy)
				}
				return out.String(), err
			}
			if text, err := check(true); err == nil || strings.Count(text, "문제 결함 없음") != 3 {
				t.Errorf("%v\n%s", err, text)
			}
			if text, _ := check(false); strings.Count(text, "확인 결함 없음") != 3 {
				t.Errorf("%s", text)
			}
		})
	}
}
