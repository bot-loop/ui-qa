package heal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/bot-loop/ui-qa/report"
)

const specPath = "e2e/tests/cart.spec.ts"

const baseSpec = `import { expect, test } from './fixtures';

test('담기', { annotation: { type: 'tc', description: 'demo-add' } }, async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: '담기' }).click();
  await expect(page.getByTestId('count')).toHaveText('1');
});
`

var baseFiles = map[string]string{
	specPath:                   baseSpec,
	"e2e/tests/fixtures.ts":    "export { expect, test } from '@playwright/test';\n",
	"e2e/expect/demo-add.yaml": "status: 200\n",
	"e2e/playwright.config.ts": "export default { retries: 0 };\n",
}

var fixedSpec = strings.Replace(baseSpec, "name: '담기'", "name: '장바구니에 담기'", 1)

var failing = []report.Test{{TC: "demo-add", File: "cart.spec.ts", Status: "failed"}}

type agentFunc func(ctx context.Context, workDir string) error

func (f agentFunc) Repair(ctx context.Context, workDir string, _ []report.Test) error {
	return f(ctx, workDir)
}

// edit은 작업 사본의 파일을 쓰는 가짜 Agent다.
func edit(name, content string) agentFunc {
	return func(_ context.Context, workDir string) error {
		return os.WriteFile(filepath.Join(workDir, filepath.FromSlash(name)), []byte(content), 0o644)
	}
}

type fakeTester struct {
	result report.Report
	calls  int
	spec   string // 마지막 실행 때의 spec
}

func (f *fakeTester) Test(_ context.Context, workDir string) (report.Report, error) {
	f.calls++
	b, err := os.ReadFile(filepath.Join(workDir, filepath.FromSlash(specPath)))
	f.spec = string(b)
	return f.result, err
}

func passing() *fakeTester {
	return &fakeTester{result: report.Report{Tests: []report.Test{{TC: "demo-add", File: "cart.spec.ts", Status: "passed"}}}}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func newConfig(t *testing.T) Config {
	t.Helper()
	repo := t.TempDir()
	for name, content := range baseFiles {
		path := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-qm", "base")
	return Config{
		RepoDir: repo, Base: "HEAD", Dir: filepath.Join(repo, "out", "run", "_heal"),
		NodeModules: t.TempDir(), Failing: failing,
	}
}

func saved(t *testing.T, cfg Config) Proposal {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cfg.Dir, "heal.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p Proposal
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func assertNoPatch(t *testing.T, cfg Config) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(cfg.Dir, "proposal.patch")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("proposal.patch가 있음: %v", err)
	}
}

func codes(p Proposal) []string {
	var out []string
	for _, f := range p.Guard.Violations {
		out = append(out, f.Code)
	}
	return out
}

// 모든 테스트가 통과한 보고서가 있어도 playwright가 실패 종료하면 제안하지 않는다.
func TestProposeRejectsExitCode(t *testing.T) {
	const cartSpec = `{"title":"담기","file":"cart.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-add"}],"expectedStatus":"passed","results":[]}]}`
	cart := []report.Test{{TC: "demo-add", File: "cart.spec.ts", Title: "담기"}}
	for name, c := range map[string]struct {
		exit   string
		status Status
		after  []string
	}{
		"zero":    {"0", Proposed, nil},
		"nonzero": {"1", Rejected, []string{"exit_failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := newConfig(t)
			fakeNpx(t, npxBody(cartSpec, `echo '{"config":{"version":"1.66.1"},"suites":[{"specs":[{"title":"담기","file":"cart.spec.ts","tests":[{"annotations":[{"type":"tc","description":"demo-add"}],"expectedStatus":"passed","results":[{"status":"passed"}]}]}]}]}' > ../out/$UIQA_RUN_ID/_raw/report.json
exit `+c.exit))
			p, err := Propose(t.Context(), cfg, edit(specPath, fixedSpec), Playwright{Demo: "/demo", Tests: cart})
			if err != nil {
				t.Fatal(err)
			}
			var after []string
			for _, problem := range p.After {
				after = append(after, problem.Code)
			}
			if p.Status != c.status || !slices.Equal(after, c.after) || saved(t, cfg).Status != c.status {
				t.Fatalf("proposal = %+v", p)
			}
			if c.status == Rejected {
				assertNoPatch(t, cfg)
			}
		})
	}
}

func TestProposeSelectorRepair(t *testing.T) {
	cfg := newConfig(t)
	tester := passing()
	p, err := Propose(t.Context(), cfg, edit(specPath, fixedSpec), tester)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != Proposed || tester.calls != 1 || tester.spec != fixedSpec || len(p.After) != 0 || len(p.Guard.Selectors) != 1 {
		t.Fatalf("proposal = %+v, tester = %+v", p, tester)
	}
	if got := saved(t, cfg); got.Status != Proposed {
		t.Errorf("heal.json status = %q", got.Status)
	}
	// patch를 base에 적용하면 고친 내용이 나와야 한다.
	gitRun(t, cfg.RepoDir, "apply", filepath.Join(cfg.Dir, "proposal.patch"))
	got, err := os.ReadFile(filepath.Join(cfg.RepoDir, filepath.FromSlash(specPath)))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != fixedSpec {
		t.Errorf("적용한 결과 = %q", got)
	}
	// node_modules는 비교 대상인 e2e/ 밖의 링크다.
	if target, err := os.Readlink(filepath.Join(cfg.Dir, "work", "node_modules")); err != nil || target != cfg.NodeModules {
		t.Errorf("node_modules = %q, %v", target, err)
	}
}

func TestProposeRejects(t *testing.T) {
	for name, c := range map[string]struct{ path, content, code string }{
		"fixme":       {specPath, strings.Replace(fixedSpec, "await page.goto('/');", "test.fixme();\n  await page.goto('/');", 1), "disabled_test"},
		"assertion":   {specPath, strings.Replace(baseSpec, "toHaveText('1')", "toHaveText('0')", 1), "assertion_changed"},
		"expect_file": {"e2e/expect/demo-add.yaml", "status: 500\n", "outside_repair"},
		"config":      {"e2e/playwright.config.ts", "export default { retries: 3 };\n", "outside_repair"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := newConfig(t)
			tester := passing()
			p, err := Propose(t.Context(), cfg, edit(c.path, c.content), tester)
			if err != nil {
				t.Fatal(err)
			}
			if p.Status != Rejected || !slices.Contains(codes(p), c.code) {
				t.Errorf("status=%q violations=%q, want %q", p.Status, codes(p), c.code)
			}
			if saved(t, cfg).Status != Rejected {
				t.Error("heal.json이 rejected가 아님")
			}
			assertNoPatch(t, cfg)
		})
	}
}

func TestProposeDoesNotRunRejected(t *testing.T) {
	tester := passing()
	spec := strings.Replace(baseSpec, "await page.goto('/');", "await page.goto('/');\n  test.skip();", 1)
	if _, err := Propose(t.Context(), newConfig(t), edit(specPath, spec), tester); err != nil {
		t.Fatal(err)
	}
	if tester.calls != 0 {
		t.Errorf("거부한 코드를 %d번 실행함", tester.calls)
	}
}

func TestProposeRejectsSkippedRerun(t *testing.T) {
	cfg := newConfig(t)
	tester := passing()
	tester.result.Tests = append(tester.result.Tests, report.Test{TC: "demo-other", Status: "skipped"})
	p, err := Propose(t.Context(), cfg, edit(specPath, fixedSpec), tester)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != Rejected || !slices.ContainsFunc(p.After, func(x report.Problem) bool { return x.Code == "skipped" }) {
		t.Errorf("proposal = %+v", p)
	}
	assertNoPatch(t, cfg)
}

func TestProposeRejectsUnpassedRerun(t *testing.T) {
	for name, tests := range map[string][]report.Test{
		"still_failing": {{TC: "demo-add", Status: "failed"}},
		"other_failing": {{TC: "demo-add", Status: "passed"}, {TC: "demo-other", Status: "timedOut"}},
		"target_gone":   {{TC: "demo-other", Status: "passed"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := newConfig(t)
			p, err := Propose(t.Context(), cfg, edit(specPath, fixedSpec), &fakeTester{result: report.Report{Tests: tests}})
			if err != nil {
				t.Fatal(err)
			}
			if p.Status != Rejected || !slices.ContainsFunc(p.After, func(x report.Problem) bool { return x.Code == "not_passed" }) {
				t.Errorf("proposal = %+v", p)
			}
			assertNoPatch(t, cfg)
		})
	}
}

func TestProposeNoChange(t *testing.T) {
	cfg := newConfig(t)
	tester := passing()
	p, err := Propose(t.Context(), cfg, agentFunc(func(context.Context, string) error { return nil }), tester)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != NoChange || tester.calls != 0 || saved(t, cfg).Status != NoChange {
		t.Errorf("proposal = %+v, calls = %d", p, tester.calls)
	}
}

func TestProposeNothingFailing(t *testing.T) {
	cfg := newConfig(t)
	cfg.Failing = nil
	p, err := Propose(t.Context(), cfg, agentFunc(func(context.Context, string) error {
		t.Error("수리 대상이 없는데 에이전트를 실행함")
		return nil
	}), passing())
	if err != nil || p.Status != NoChange {
		t.Errorf("status=%q err=%v", p.Status, err)
	}
}

func TestProposeAgentError(t *testing.T) {
	cfg := newConfig(t)
	tester := passing()
	broken := errors.New("exit status 125")
	agent := agentFunc(func(ctx context.Context, work string) error {
		return errors.Join(edit(specPath, fixedSpec)(ctx, work), broken)
	})
	if _, err := Propose(t.Context(), cfg, agent, tester); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if tester.calls != 0 {
		t.Error("실패한 에이전트의 결과를 실행함")
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, "work")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("작업 사본이 남음: %v", err)
	}
	assertNoPatch(t, cfg)
}

// 상한 시간이 지나면 Agent가 nil을 돌려줘도 실패다.
func TestProposeAgentTimeout(t *testing.T) {
	cfg := newConfig(t)
	tester := passing()
	// git을 부르는 앞 단계는 가짜 시계 밖에서 할 수 없어 repair만 확인한다.
	synctest.Test(t, func(t *testing.T) {
		err := repair(t.Context(), agentFunc(func(ctx context.Context, _ string) error {
			<-ctx.Done()
			return nil
		}), cfg.Dir, failing)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
	})
	if tester.calls != 0 {
		t.Error("실행함")
	}
}

func TestProposeWorkExists(t *testing.T) {
	cfg := newConfig(t)
	if err := os.MkdirAll(filepath.Join(cfg.Dir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Propose(t.Context(), cfg, edit(specPath, fixedSpec), passing()); !errors.Is(err, os.ErrExist) {
		t.Errorf("err = %v", err)
	}
}

func TestProposeSymlink(t *testing.T) {
	cfg := newConfig(t)
	agent := agentFunc(func(_ context.Context, work string) error {
		return os.Symlink("/etc/hosts", filepath.Join(work, "e2e", "tests", "link.ts"))
	})
	if _, err := Propose(t.Context(), cfg, agent, passing()); err == nil {
		t.Error("심볼릭 링크가 통과함")
	}
}

// 예시 정책의 주석이 아닌 줄에 GitHub 토큰 이름이 없어야 한다.
func TestPolicyExampleHasNoGitHubToken(t *testing.T) {
	b, err := os.ReadFile("../docs/examples/healer-policy.toml")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		found = found || strings.HasPrefix(line, "pass = [")
		for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
			if strings.Contains(line, name) {
				t.Errorf("정책 예시에 %s가 있음: %s", name, line)
			}
		}
	}
	if !found {
		t.Error("env.pass 줄이 없음")
	}
}
