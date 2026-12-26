package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/triage"
)

// maxTries는 간헐적인 결함이 실패를 일으킬 때까지 다시 해 보는 횟수다.
const maxTries = 8

// check는 결함마다 실제로 테스트를 실패시키는지만 본다. 원인을 판정하지 않아 기준을 정하기 전에도 쓴다.
func check(ctx context.Context, only string, kind bool, stdout io.Writer) error {
	work := filepath.Join("out", "failure-cause", fmt.Sprintf("check-%d", time.Now().UnixMilli()))
	l, err := newLab(work, "")
	if err != nil {
		return err
	}
	n := 0
	return checkFaults(only, kind, stdout, func(c failurecause.Case, broken bool) (outcome, error) {
		n++
		return l.attempt(ctx, fmt.Sprintf("k%d", n), c, broken, broken)
	})
}

// checkFaults는 결함 없는 실행과 결함마다의 실행을 attempt에 맡기고 결과를 확인한다.
func checkFaults(only string, kind bool, stdout io.Writer, attempt func(c failurecause.Case, broken bool) (outcome, error)) error {
	bad := 0
	show := func(name string, ok bool, detail string) error {
		mark := "확인"
		if !ok {
			mark = "문제"
			bad++
		}
		_, err := fmt.Fprintf(stdout, "%s %s: %s\n", mark, name, detail)
		return err
	}
	if only == "" {
		// 결함이 없는데 실패하면 아래의 실패도 결함 탓인지 알 수 없다. Pod도 결함을 빼고 띄워 본다.
		base := failurecause.Case{}
		if kind {
			base = failurecause.Case{Fault: "pod-leak", Cause: triage.Product}
		}
		for _, tc := range []string{"fc-cart", "fc-order", "fc-pair"} {
			base.TC = tc
			o, err := attempt(base, false)
			if err != nil {
				return err
			}
			if err := show("결함 없음 "+tc, !o.failed(), string(o.result.Verdict)); err != nil {
				return err
			}
		}
	}
	matched := false
	for _, f := range failurecause.Faults {
		if only != "" && f.ID != only || only == "" && f.Kind != kind {
			continue
		}
		matched = true
		for _, point := range []failurecause.Point{failurecause.CartAdd, failurecause.CartView, failurecause.Order} {
			if (f.Symptom == "intermittent" || f.Kind) && point != failurecause.CartAdd {
				continue // 요청을 가리지 않는 결함은 한 번만 본다
			}
			c := failurecause.Case{Fault: f.ID, Cause: f.Cause, Point: point, Status: 503, TC: failurecause.TCsFor(f, point)[0]}
			tries, failed := 1, 0
			if f.Symptom == "intermittent" {
				tries = maxTries
			}
			var last outcome
			var err error
			for range tries {
				if last, err = attempt(c, true); err != nil {
					return err
				}
				if last.failed() {
					failed++
				}
			}
			in := failurecause.NewInput("check", last.result, last.test, last.log, last.facts)
			leaks, err := failurecause.Leaks(in)
			if err != nil {
				return err
			}
			detail := fmt.Sprintf("%d번 가운데 %d번 실패, 로그 %d줄, 사실 %d개", tries, failed, len(last.log), len(last.facts))
			for _, fact := range last.facts {
				detail += fmt.Sprintf(", %s(%s)", fact.What, fact.Detail)
			}
			if len(leaks) > 0 {
				detail += ", 정답이 샘: " + strings.Join(leaks, ", ")
			}
			// 간헐적인 결함이 늘 실패하면 다시 돌리면 통과하는 증상이 아니다.
			ok := failed > 0 && len(leaks) == 0 && (f.Symptom != "intermittent" || failed < tries)
			if err := show(fmt.Sprintf("%s %s %s", f.ID, point.Method, point.Path), ok, detail); err != nil {
				return err
			}
		}
	}
	if !matched {
		return errUsage
	}
	if bad > 0 {
		return fmt.Errorf("문제 %d개", bad)
	}
	return nil
}

// meta는 어떤 기준과 규칙으로 모았는지다.
type meta struct {
	CriteriaCommit string `json:"criteria_commit"`
	Commit         string `json:"commit"` // 규칙과 프롬프트의 판
	Kind           bool   `json:"kind"`
	Cases          int    `json:"cases"`
}

// errDirty는 커밋하지 않은 변경이 있는 것이다. 어떤 판으로 쟀는지 남길 수 없다.
var errDirty = errors.New("커밋하지 않은 변경이 있음. 기준, 규칙, 프롬프트를 먼저 커밋해야 함")

// errChanged는 모으기 시작한 뒤에 기준이나 코드가 바뀐 것이다.
var errChanged = errors.New("모을 때와 기준이나 커밋이 다름. 새 폴더에 처음부터 모아야 함")

// committed는 기준 파일이 커밋한 그대로인지 확인하고 그 커밋을 돌려준다.
func committed(ctx context.Context) (criteria, head string, err error) {
	dirty, err := command(ctx, nil, "git", "status", "--porcelain")
	if err != nil {
		return "", "", err
	}
	if dirty != "" {
		return "", "", errDirty
	}
	if criteria, err = command(ctx, nil, "git", "log", "-1", "--format=%H", "--", criteriaPath); err != nil {
		return "", "", err
	}
	head, err = command(ctx, nil, "git", "rev-parse", "HEAD")
	return strings.TrimSpace(criteria), strings.TrimSpace(head), err
}

// errPrompt는 실행 파일에 든 프롬프트가 커밋한 것과 다른 것이다.
var errPrompt = errors.New("실행 파일에 든 프롬프트가 커밋한 프롬프트와 다름. fc를 다시 빌드해야 함")

// samePrompt는 바꾼 프롬프트로 빌드한 실행 파일을 막는다. 파일만 되돌리면 committed는 알 수 없다.
func samePrompt(ctx context.Context) error {
	text, err := command(ctx, nil, "git", "show", "HEAD:"+promptPath)
	if err == nil && text != failurecause.PromptTemplate() {
		err = errPrompt
	}
	return err
}

// finished는 앞에서 이미 모았거나 뺀 사례인지 본다. 뺀 사례를 실패할 때까지 되풀이하면 뺀 수가 뜻을 잃는다.
func finished(id string, done []failurecause.Case, skipped []unfailed) bool {
	return slices.ContainsFunc(done, func(d failurecause.Case) bool { return d.ID == id }) ||
		slices.ContainsFunc(skipped, func(u unfailed) bool { return u.Dropped && u.Case == id })
}

// collect는 사례마다 증거를 모으고 규칙의 판정(조건 A)을 남긴다. 멈췄다 다시 부르면 이어서 한다.
func collect(ctx context.Context, dir string, kind bool, stdout io.Writer) error {
	criteria, err := failurecause.LoadCriteria(criteriaPath)
	if err != nil {
		return err
	}
	m := meta{Kind: kind}
	if m.CriteriaCommit, m.Commit, err = committed(ctx); err != nil {
		return err
	}
	if err := samePrompt(ctx); err != nil {
		return err
	}
	faults := slices.DeleteFunc(slices.Clone(failurecause.Faults), func(f failurecause.Fault) bool { return f.Kind && !kind })
	plan := failurecause.Plan(faults, criteria.PerCause, criteria.Seed)
	m.Cases = len(plan)
	if err := sameMeta(filepath.Join(dir, "meta.json"), m); err != nil {
		return err
	}
	l, err := newLab(filepath.Join(dir, "work"), criteria.Expect)
	if err != nil {
		return err
	}
	return gatherAll(dir, plan, func(c failurecause.Case) (*failurecause.Input, failurecause.Answer, int, error) {
		return l.gather(ctx, c, criteria.VersionReruns)
	}, stdout)
}

// gatherer는 사례 하나의 증거와 조건 A의 판정을 만든다. 끝내 실패하지 않으면 증거가 nil이다.
type gatherer func(failurecause.Case) (in *failurecause.Input, a failurecause.Answer, unfailed int, err error)

// repair는 앞 실행이 쓰다 끊긴 자리를 버린다. 정답이 없는 사례는 다시 모으므로 남은 조건 A의 답은 겹친다.
func repair(dir string) error {
	for _, name := range []string{"truth.jsonl", "answers.jsonl", "unfailed.jsonl"} {
		if err := trimPartialLine(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	done, err := load[failurecause.Case](filepath.Join(dir, "truth.jsonl"))
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "answers.jsonl")
	answers, err := load[failurecause.Answer](path)
	if err != nil {
		return err
	}
	var kept []byte
	dropped := false
	for _, a := range answers {
		if a.Condition == failurecause.RulesOnly && !finished(a.Case, done, nil) {
			dropped = true
			continue
		}
		data, err := json.Marshal(a)
		if err != nil {
			return err
		}
		kept = append(append(kept, data...), '\n')
	}
	if !dropped {
		return nil
	}
	return replaceFile(path, kept)
}

// trimPartialLine은 줄바꿈으로 끝나지 않은 마지막 줄을 버린다.
func trimPartialLine(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if end := bytes.LastIndexByte(data, '\n') + 1; end < len(data) {
		return os.Truncate(path, int64(end))
	}
	return nil
}

// replaceFile은 쓰다 끊겨도 앞의 내용이나 새 내용 가운데 하나가 남게 쓴다.
func replaceFile(path string, data []byte) error {
	if err := writeFile(path+".tmp", data); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// gatherAll은 계획한 사례 가운데 남은 것을 모은다.
func gatherAll(dir string, plan []failurecause.Case, gather gatherer, stdout io.Writer) error {
	if err := repair(dir); err != nil {
		return err
	}
	truth := filepath.Join(dir, "truth.jsonl")
	done, err := load[failurecause.Case](truth)
	if err != nil {
		return err
	}
	unfailedPath := filepath.Join(dir, "unfailed.jsonl")
	skipped, err := load[unfailed](unfailedPath)
	if err != nil {
		return err
	}
	for i, c := range plan {
		if finished(c.ID, done, skipped) {
			continue
		}
		in, answer, runs, err := gather(c)
		if err != nil {
			return fmt.Errorf("%d번째 사례: %w", i+1, err)
		}
		if runs > 0 {
			// 실패하지 않은 실행은 표본에서 빼지만 수를 남긴다.
			if err := appendJSON(unfailedPath, unfailed{c.ID, c.Fault, runs, in == nil}); err != nil {
				return err
			}
		}
		if in == nil {
			if _, err := fmt.Fprintf(stdout, "%d/%d 실패하지 않아 뺌\n", i+1, len(plan)); err != nil {
				return err
			}
			continue
		}
		data, err := json.MarshalIndent(in, "", "  ")
		if err != nil {
			return err
		}
		// 정답을 마지막에 쓴다. 앞의 쓰기가 실패하면 정답을 남기지 않아 정답이 있는 사례는 증거와 판정이 모두 있다.
		if err := writeFile(filepath.Join(dir, "inputs", c.ID+".json"), append(data, '\n')); err != nil {
			return err
		}
		if err := appendJSON(filepath.Join(dir, "answers.jsonl"), answer); err != nil {
			return err
		}
		if err := appendJSON(truth, c); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%d/%d\n", i+1, len(plan)); err != nil {
			return err
		}
	}
	return nil
}

// sameMeta는 앞 실행과 다른 기준이나 코드로 이어서 모으는 것을 막는다.
func sameMeta(path string, m meta) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	old, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return replaceFile(path, data)
	}
	if err == nil && string(old) != string(data) {
		err = fmt.Errorf("%s: %w", path, errChanged)
	}
	return err
}

// readMeta는 증거를 모은 기록을 읽는다. run을 하지 않은 폴더면 오류다.
func readMeta(dir string) (meta, error) {
	var m meta
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(data, &m)
}

// unfailed는 실패하지 않아 표본에서 뺀 실행이다.
type unfailed struct {
	Case    string `json:"case"`
	Fault   string `json:"fault"`
	Runs    int    `json:"runs"`
	Dropped bool   `json:"dropped"` // maxTries번 모두 실패하지 않아 사례까지 뺌
}

// gather는 사례 하나를 처음 실행, 다시 실행, 버전 비교 순서로 돌린다. 끝내 실패하지 않으면 in이 nil이다.
func (l lab) gather(ctx context.Context, c failurecause.Case, reruns int) (
	in *failurecause.Input, a failurecause.Answer, unfailed int, err error) {
	n := 0
	attempt := func(product, environment bool) (outcome, error) {
		n++
		// 멈췄다 다시 부르면 같은 사례의 앞 폴더가 남아 있어 시각을 더한다.
		return l.attempt(ctx, fmt.Sprintf("%s-%d-%x", c.ID, n, time.Now().UnixMilli()), c, product, environment)
	}
	var first outcome
	for {
		if first, err = attempt(true, true); err != nil {
			return nil, a, unfailed, err
		}
		if first.failed() {
			break
		}
		if unfailed++; unfailed == maxTries {
			return nil, a, unfailed, nil
		}
	}
	again, err := attempt(true, !c.Transient)
	if err != nil {
		return nil, a, unfailed, err
	}
	input := failurecause.NewInput(c.ID, first.result, first.test, first.log, first.facts)
	input.Rerun = again.result.Verdict
	input.Versions = &failurecause.Versions{}
	for range reruns {
		older, err := attempt(c.Preexisting, !c.Transient)
		if err != nil {
			return nil, a, unfailed, err
		}
		newer, err := attempt(true, !c.Transient)
		if err != nil {
			return nil, a, unfailed, err
		}
		input.Versions.Old = append(input.Versions.Old, older.result.Verdict)
		input.Versions.New = append(input.Versions.New, newer.result.Verdict)
	}
	leaks, err := failurecause.Leaks(input)
	if err == nil && len(leaks) > 0 {
		err = fmt.Errorf("증거에 정답이 샘: %s", strings.Join(leaks, ", "))
	}
	if err != nil {
		return nil, a, unfailed, err
	}
	classified, err := triage.Classify(first.result.TC, []judge.Result{first.result}, []report.Test{first.test},
		[]judge.Result{again.result})
	if err != nil {
		return nil, a, unfailed, err
	}
	a = failurecause.Answer{Case: c.ID, Condition: failurecause.RulesOnly, Try: 1, Cause: classified.Failures[0].Candidate}
	return &input, a, unfailed, nil
}

func load[T any](path string) ([]T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := readJSONL[T](data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

// errMaxCalls는 모델 호출이 사람이 정한 상한을 넘는 것이다.
var errMaxCalls = errors.New("모델 호출 상한")

// call은 모델을 부르기 직전에 남기는 기록이다. 실패한 호출도 상한에 들어간다.
type call struct {
	Case      string                 `json:"case"`
	Condition failurecause.Condition `json:"condition"`
	Try       int                    `json:"try"`
}

// errUnrecorded는 호출 기록보다 모델의 답이 많은 것이다. 기록이 지워지면 상한이 처음부터 다시 시작된다.
var errUnrecorded = errors.New("calls.jsonl에 없는 모델의 답이 있음")

// recorded는 모델의 답마다 호출 기록이 하나씩 있는지 본다. 조건 A의 답은 모델을 부르지 않는다.
func recorded(answers []failurecause.Answer, calls []call) error {
	left := map[call]int{}
	for _, c := range calls {
		left[c]++
	}
	for _, a := range answers {
		if a.Condition == failurecause.RulesOnly {
			continue
		}
		k := call{a.Case, a.Condition, a.Try}
		if left[k] == 0 {
			return fmt.Errorf("%w: %s %s %d번째. 모델을 부르거나 지표를 내지 않음", errUnrecorded, a.Case, a.Condition, a.Try)
		}
		left[k]--
	}
	return nil
}

// modelEnv는 모델 명령에 늘 넘기는 환경 변수다.
var modelEnv = []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE"}

// askModel은 모델 명령을 빈 폴더에서 실행한다. 명령이 저장소와 정답, 앞 호출이 남긴 파일을 보지 못하게 한다.
// 환경 변수는 modelEnv와 extra의 이름만 넘긴다. GitHub 토큰은 runner.Command가 먼저 빼므로 extra에 적어도 넘어가지 않는다.
func askModel(ctx context.Context, name, extra []string, prompt string) (answer string, err error) {
	empty, err := os.MkdirTemp("", "fc-judge")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(empty)) }()
	cmd := runner.Command(ctx, name[0], name[1:]...)
	cmd.Dir, cmd.Stdin = empty, strings.NewReader(prompt)
	cmd.Env = slices.DeleteFunc(cmd.Env, func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return !slices.Contains(modelEnv, key) && !slices.Contains(extra, key)
	})
	raw, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("모델 명령: %w", err)
	}
	return string(raw), nil
}

// ask는 저장한 증거를 조건 B, C, D로 모델에 묻는다. 멈췄다 다시 부르면 이어서 한다.
func ask(ctx context.Context, dir string, stdout io.Writer) error {
	criteria, err := failurecause.LoadCriteria(criteriaPath)
	if err != nil {
		return err
	}
	cases, err := load[failurecause.Case](filepath.Join(dir, "truth.jsonl"))
	if err != nil {
		return err
	}
	// 다른 기준, 프롬프트, 규칙으로 얻은 답이 섞이지 않게 모을 때와 같은 커밋에서만 묻는다.
	m, err := readMeta(dir)
	if err != nil {
		return err
	}
	now := m
	if now.CriteriaCommit, now.Commit, err = committed(ctx); err != nil {
		return err
	}
	if now != m {
		return fmt.Errorf("%s: %w", dir, errChanged)
	}
	if err := samePrompt(ctx); err != nil {
		return err
	}
	path := filepath.Join(dir, "answers.jsonl")
	answers, err := load[failurecause.Answer](path)
	if err != nil {
		return err
	}
	type job struct {
		a      failurecause.Answer
		prompt string
	}
	var jobs []job
	for _, c := range cases {
		data, err := os.ReadFile(filepath.Join(dir, "inputs", c.ID+".json"))
		if err != nil {
			return err
		}
		var in failurecause.Input
		if err := json.Unmarshal(data, &in); err != nil {
			return err
		}
		for _, cond := range []failurecause.Condition{failurecause.LLMOnly, failurecause.RulesThenLLM, failurecause.WithVersions} {
			prompt, err := failurecause.Prompt(in, cond)
			if err != nil {
				return err
			}
			for try := 1; try <= criteria.Repeats; try++ {
				if !slices.ContainsFunc(answers, func(a failurecause.Answer) bool {
					return a.Case == c.ID && a.Condition == cond && a.Try == try
				}) {
					jobs = append(jobs, job{failurecause.Answer{Case: c.ID, Condition: cond, Try: try}, prompt})
				}
			}
		}
	}
	callsPath := filepath.Join(dir, "calls.jsonl")
	calls, err := load[call](callsPath)
	if err != nil {
		return err
	}
	if err := recorded(answers, calls); err != nil {
		return err
	}
	// 도중에 상한에 걸리면 일부만 판정한 조건이 남아 시작하기 전에 확인한다.
	if len(calls)+len(jobs) > criteria.MaxCalls {
		return fmt.Errorf("%w: 이미 부른 %d번(실패 포함)에 남은 %d번을 더하면 상한 %d번을 넘음. 모델을 부르지 않음",
			errMaxCalls, len(calls), len(jobs), criteria.MaxCalls)
	}
	for i, j := range jobs {
		if err := appendJSON(callsPath, call{j.a.Case, j.a.Condition, j.a.Try}); err != nil {
			return err
		}
		start := time.Now()
		if j.a.Raw, err = askModel(ctx, criteria.JudgeCommand, criteria.JudgeEnv, j.prompt); err != nil {
			return err
		}
		j.a.TookMs = time.Since(start).Milliseconds()
		if j.a.Cause, err = failurecause.ParseCause(j.a.Raw); err != nil {
			j.a.Cause, j.a.Invalid = triage.Unclassified, true
		}
		if err := appendJSON(path, j.a); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%d/%d\n", i+1, len(jobs)); err != nil {
			return err
		}
	}
	return nil
}

// score는 저장한 정답과 판정만으로 지표를 다시 계산한다. 코드가 바뀌어도 되지만 기준은 모을 때와 같아야 한다.
func score(ctx context.Context, dir string, stdout io.Writer) error {
	criteria, err := failurecause.LoadCriteria(criteriaPath)
	if err != nil {
		return err
	}
	m, err := readMeta(dir)
	if err != nil {
		return err
	}
	// 결과를 본 뒤 허용값을 고치지 못하게 한다.
	if _, err := command(ctx, nil, "git", "diff", "--quiet", m.CriteriaCommit, "--", criteriaPath); err != nil {
		return fmt.Errorf("%s: %w: %w", criteriaPath, errChanged, err)
	}
	skipped, err := load[unfailed](filepath.Join(dir, "unfailed.jsonl"))
	if err != nil {
		return err
	}
	cases, err := load[failurecause.Case](filepath.Join(dir, "truth.jsonl"))
	if err != nil {
		return err
	}
	answers, err := load[failurecause.Answer](filepath.Join(dir, "answers.jsonl"))
	if err != nil {
		return err
	}
	calls, err := load[call](filepath.Join(dir, "calls.jsonl"))
	if err != nil {
		return err
	}
	if err := recorded(answers, calls); err != nil {
		return err
	}
	scores, err := failurecause.Evaluate(cases, answers, criteria.Seed)
	if err != nil {
		return err
	}
	text := failurecause.Markdown(cases, scores)
	left, short := sample(m, criteria.PerCause, cases, skipped)
	text += left
	text += fmt.Sprintf("\n### 기준과 비교\n\n- 허용값: 제품 버그 오판율 %.1f%%, 배포를 괜히 막은 비율 %.1f%%\n",
		100**criteria.MaxMiss, 100**criteria.MaxBlock)
	if len(short) > 0 {
		text += "- 판정하지 않음. 표본이 모자람: " + strings.Join(short, ", ") + "\n"
		_, err = io.WriteString(stdout, text)
		return err
	}
	for _, c := range failurecause.Conditions {
		if s, ok := scores[c]; ok {
			verdict := "못 미침"
			if s.Miss.Total > 0 && s.Block.Total > 0 && s.Miss.Value() <= *criteria.MaxMiss && s.Block.Value() <= *criteria.MaxBlock {
				verdict = "충족"
			}
			text += fmt.Sprintf("- %s: %s\n", c, verdict)
		}
	}
	_, err = io.WriteString(stdout, text)
	return err
}

// sample은 표본에서 뺀 수를 적고, 기준과 비교하기에 모자란 까닭을 돌려준다.
func sample(m meta, perCause int, cases []failurecause.Case, skipped []unfailed) (text string, short []string) {
	runs, dropped := map[string]int{}, map[string]int{}
	total := 0
	for _, u := range skipped {
		runs[u.Fault] += u.Runs
		if u.Dropped {
			dropped[u.Fault]++
			total++
		}
	}
	text = fmt.Sprintf("\n### 표본\n\n- 계획 %d건, 모은 사례 %d건, 끝내 실패하지 않아 뺀 사례 %d건\n", m.Cases, len(cases), total)
	for _, f := range slices.Sorted(maps.Keys(runs)) {
		text += fmt.Sprintf("- %s: 실패하지 않아 뺀 실행 %d번, 뺀 사례 %d건\n", f, runs[f], dropped[f])
	}
	if done := len(cases) + total; done < m.Cases {
		short = append(short, fmt.Sprintf("계획 %d건 가운데 %d건만 실행함", m.Cases, done))
	}
	for _, cause := range []triage.Cause{triage.Product, triage.Environment} {
		n := 0
		for _, c := range cases {
			if c.Cause == cause {
				n++
			}
		}
		if n < perCause {
			short = append(short, fmt.Sprintf("%s %d건(기준 %d건)", cause, n, perCause))
		}
	}
	return text, short
}
