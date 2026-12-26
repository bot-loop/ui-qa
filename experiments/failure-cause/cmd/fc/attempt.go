package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/serverlog"
	"github.com/bot-loop/ui-qa/triage"
)

const (
	specPath = "experiments/failure-cause/tests/failure-cause.spec.ts"
	frontEnd = "20942"
	// testTimeout은 화면 단언의 기본 제한 시간 5초보다 길고 hangTime보다 짧다.
	testTimeout    = "10000"
	attemptTimeout = 2 * time.Minute
)

// lab은 e2e/의 사본에 시험 묶음을 넣은 작업 폴더다.
type lab struct {
	dir, bin     string
	titles       map[string]string // TC id → 테스트 제목
	expectations map[string]judge.Expectation
}

var testPattern = regexp.MustCompile(`(?m)^test\('([^']+)', \{ annotation: \{ type: 'tc', description: '([^']+)' \} \}`)

func newLab(dir, expectDir string) (lab, error) {
	l := lab{titles: map[string]string{}, expectations: map[string]judge.Expectation{}}
	var err error
	if l.dir, err = filepath.Abs(dir); err != nil {
		return l, err
	}
	if l.bin, err = os.Executable(); err != nil {
		return l, err
	}
	spec, err := os.ReadFile(specPath)
	if err != nil {
		return l, fmt.Errorf("저장소 루트에서 실행해야 함: %w", err)
	}
	for _, m := range testPattern.FindAllSubmatch(spec, -1) {
		l.titles[string(m[2])] = string(m[1])
	}
	modules, err := filepath.Abs("e2e/node_modules")
	if err != nil {
		return l, err
	}
	if _, err := os.Stat(modules); err != nil {
		return l, fmt.Errorf("e2e/에서 npm ci --ignore-scripts를 먼저 실행해야 함: %w", err)
	}
	e2e := filepath.Join(l.dir, "e2e")
	if err := os.RemoveAll(e2e); err != nil {
		return l, err
	}
	for _, name := range []string{"package.json", "playwright.config.ts", "tsconfig.json", "tests/fixtures.ts"} {
		data, err := os.ReadFile(filepath.Join("e2e", name))
		if err != nil {
			return l, err
		}
		if err := writeFile(filepath.Join(e2e, name), data); err != nil {
			return l, err
		}
	}
	if err := errors.Join(writeFile(filepath.Join(e2e, "tests", filepath.Base(specPath)), spec),
		os.Symlink(modules, filepath.Join(e2e, "node_modules"))); err != nil {
		return l, err
	}
	if expectDir == "" {
		return l, nil
	}
	for tc := range l.titles {
		if l.expectations[tc], err = judge.LoadExpectation(filepath.Join(expectDir, tc+".yaml")); err != nil {
			return l, fmt.Errorf("사람이 정한 기대값이 있어야 함: %w", err)
		}
	}
	return l, nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// outcome은 테스트 한 번의 판정과 증거다.
type outcome struct {
	result judge.Result
	test   report.Test
	log    []serverlog.Record
	facts  []failurecause.Fact
}

func (o outcome) failed() bool {
	return o.result.Verdict == judge.Fail || o.result.Verdict == judge.Undecidable
}

// setupFor는 사례의 결함 가운데 product나 environment로 고른 쪽만 넣는다.
func setupFor(c failurecause.Case, product, environment bool) setup {
	s := setup{Point: c.Point, Status: c.Status}
	if product && c.Cause == triage.Product {
		s.Defect = c.Fault
	}
	if environment && c.Cause == triage.Environment {
		s.Fault = c.Fault
	}
	return s
}

// attempt는 TC 하나를 결함을 넣거나 뺀 채로 한 번 돌린다.
func (l lab) attempt(ctx context.Context, runID string, c failurecause.Case, product, environment bool) (outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	f, ok := failurecause.FaultByID(c.Fault)
	if !ok && c.Fault != "" {
		return outcome{}, fmt.Errorf("모르는 결함: %s", c.Fault)
	}
	raw := filepath.Join(l.dir, "out", runID, "_raw")
	s := setupFor(c, product, environment)
	s.Facts = filepath.Join(raw, "facts.jsonl")
	if f.Kind {
		s.Upstream = podURL
		if err := deploy(ctx, s); err != nil {
			return outcome{}, err
		}
	}
	env, err := json.Marshal(s)
	if err != nil {
		return outcome{}, err
	}
	title, ok := l.titles[c.TC]
	if !ok {
		return outcome{}, fmt.Errorf("시험 묶음에 없는 TC: %s", c.TC)
	}
	cmd := runner.Command(ctx, "npx", "--no-install", "playwright", "test", "failure-cause",
		"--grep", regexp.QuoteMeta(title), "--timeout", testTimeout, "--workers", "1")
	cmd.Dir = filepath.Join(l.dir, "e2e")
	cmd.Env = append(cmd.Env, "UIQA_RUN_ID="+runID, "UIQA_PORT="+frontEnd,
		"UIQA_DEMO_BIN='"+l.bin+"' front", setupEnv+"="+string(env))
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	runErr := cmd.Run() // 실패한 테스트도 오류다. 보고서로 구분한다
	if ctx.Err() != nil {
		return outcome{}, ctx.Err()
	}

	logPath := filepath.Join(raw, "server.jsonl")
	var facts []observed
	if f.Kind {
		if facts, err = podEvidence(ctx, logPath); err != nil {
			return outcome{}, err
		}
		if err := undeploy(ctx); err != nil {
			return outcome{}, err
		}
	} else if facts, err = readFacts(s.Facts); err != nil {
		return outcome{}, err
	}
	r, _, err := report.Load(filepath.Join(raw, "report.json"))
	if err != nil || len(r.Tests) != 1 {
		return outcome{}, fmt.Errorf("보고서에 테스트가 하나 있어야 함(%d개): %w\n%s", len(r.Tests),
			errors.Join(err, runErr), output.String())
	}
	log, logErr := serverlog.Read(logPath)
	result := judge.Judge(runID, r, log, logErr, l.expectations, nil).Results[0]
	o := outcome{result: result, test: r.Tests[0]}
	for _, line := range log {
		if slices.Contains(result.LogLines, line.Raw) {
			o.log = append(o.log, line)
		}
	}
	for _, fact := range facts {
		o.facts = append(o.facts, failurecause.Fact{
			AtMs: fact.Time.Sub(result.StartedAt).Milliseconds(), What: fact.What, Detail: fact.Detail,
		})
	}
	return o, nil
}

func readFacts(path string) ([]observed, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return readJSONL[observed](data)
}

func readJSONL[T any](data []byte) ([]T, error) {
	var out []T
	s := bufio.NewScanner(bytes.NewReader(data))
	s.Buffer(nil, 4<<20)
	for n := 1; s.Scan(); n++ {
		var v T
		if err := json.Unmarshal(s.Bytes(), &v); err != nil {
			return nil, fmt.Errorf("%d번째 줄: %w", n, err)
		}
		out = append(out, v)
	}
	return out, s.Err()
}
