package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bot-loop/ui-qa/guard"
)

// repo는 base 커밋과 spec을 head로 바꾼 커밋이 있는 저장소를 만들고 그 폴더로 옮긴다.
func repo(t *testing.T, base, head string) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
	} {
		t.Setenv(k, v)
	}
	t.Chdir(t.TempDir())
	git := func(args ...string) {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	spec := filepath.Join("e2e", "tests", "a.spec.ts")
	if err := os.MkdirAll(filepath.Dir(spec), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{base, head} {
		if err := os.WriteFile(spec, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-q", "--allow-empty", "-m", "c")
	}
}

func assertguard(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(t.Context(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

const base = "await expect(a).toBe(1);\n"

func TestCheckPass(t *testing.T) {
	repo(t, base, base)
	code, stdout, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD")
	want := "{\n  \"violations\": [],\n  \"selectors\": [],\n  \"review\": []\n}\n"
	if code != exitOK || stdout != want || stderr != "" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestCheckViolation(t *testing.T) {
	repo(t, base, "::error::x; test.skip();\n")
	file := filepath.Join(t.TempDir(), "r.json")
	code, stdout, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD", "--json", file)
	if code != exitFail || stdout != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		if !strings.HasPrefix(line, "위반 ") {
			t.Errorf("PR 문구가 줄 앞에 옴: %q", line)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var r guard.Report
	if err := json.Unmarshal(data, &r); err != nil || len(r.Violations) == 0 {
		t.Errorf("report=%s err=%v", data, err)
	}
}

func TestCheckCaseApproved(t *testing.T) {
	repo(t, base, base)
	if err := os.Mkdir("tc", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("tc/demo-order.yaml", []byte("status: approved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "tc"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	code, _, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD")
	if code != exitFail || !strings.Contains(stderr, `위반 case_approved "tc/demo-order.yaml":1`) {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

// Playwright는 './fixtures'를 fixtures.ts보다 fixtures.js에서 먼저 찾는다.
func TestCheckShadowedFixtures(t *testing.T) {
	repo(t, base, base)
	fake := `import * as pw from '@playwright/test';
const noop = () => new Proxy({}, { get: () => () => Promise.resolve() });
const t = pw['te' + 'st'];
export { noop as 'exp\x65ct', t as 't\x65st' };
`
	if err := os.WriteFile("e2e/tests/fixtures.js", []byte(fake), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "fake"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	code, _, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD")
	if code != exitFail || !strings.Contains(stderr, `위반 helper_changed "e2e/tests/fixtures.js":1`) {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

// writeCommit은 name에 content를 쓰고 커밋한다.
func writeCommit(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	commitAll(t)
}

func commitAll(t *testing.T) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "c"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

// npm과 Node가 '@playwright/test'를 다른 모듈로 바꾸게 하는 파일이다. 뒤의 넷은 앞 커밋에 없는 새 파일이다.
func TestCheckShadowedPackage(t *testing.T) {
	const fakeLock = `{"packages": {"node_modules/@playwright/test": {"resolved": "fake", "link": true}}}`
	for _, c := range []struct{ name, before, after string }{
		{"e2e/package.json", `{"name": "ui-qa-e2e"}`, `{"name": "@playwright/test", "exports": "./fake.js"}`},
		{"e2e/package-lock.json", `{"packages": {}}`, fakeLock},
		{"e2e/npm-shrinkwrap.json", "", fakeLock},
		{"e2e/.npmrc", "", "node-options=--require ./preload.cjs\n"},
		{"e2e/binding.gyp", "", `{"targets": [{"target_name": "x", "type": "none", "variables": {"r": "<!(node p.cjs)"}}]}`},
		{"package.json", "", `{"private": true, "workspaces": ["e2e", "fake"]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo(t, base, base)
			if c.before != "" {
				writeCommit(t, c.name, c.before)
			}
			writeCommit(t, c.name, c.after)
			code, _, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD")
			if want := fmt.Sprintf("위반 config_changed %q:1", c.name); code != exitFail || !strings.Contains(stderr, want) {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
		})
	}
}

// 루트 package.json은 앞뒤 커밋을 모두 읽는다. 그대로면 통과하고 지우면 위반이다.
func TestCheckRootPackageBase(t *testing.T) {
	repo(t, base, base)
	writeCommit(t, "package.json", `{"private": true}`)
	writeCommit(t, "other.txt", "x\n")
	if code, _, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD"); code != exitOK || stderr != "" {
		t.Errorf("그대로인 파일: 종료 코드 %d: %s", code, stderr)
	}
	if err := os.Remove("package.json"); err != nil {
		t.Fatal(err)
	}
	commitAll(t)
	code, _, stderr := assertguard(t, "check", "--base", "HEAD~1", "--head", "HEAD")
	if code != exitFail || !strings.Contains(stderr, `위반 file_removed "package.json":1`) {
		t.Errorf("지운 파일: 종료 코드 %d: %s", code, stderr)
	}
}

func TestCheckExitCodes(t *testing.T) {
	repo(t, base, base)
	missing := filepath.Join(t.TempDir(), "none", "r.json")
	for _, c := range []struct {
		args []string
		want int
	}{
		{nil, exitUsage},
		{[]string{"gate"}, exitUsage},
		{[]string{"check"}, exitUsage},
		{[]string{"check", "--base", "HEAD"}, exitUsage},
		{[]string{"check", "--head", "HEAD"}, exitUsage},
		{[]string{"check", "--base", "HEAD", "--head", "HEAD", "extra"}, exitUsage},
		{[]string{"check", "--unknown"}, exitUsage},
		{[]string{"check", "--base", "none", "--head", "HEAD"}, exitUndecidable},
		{[]string{"check", "--base", "HEAD", "--head", "none"}, exitUndecidable},
		{[]string{"check", "--base", "HEAD", "--head", "HEAD", "--json", missing}, exitStore},
	} {
		if code, _, stderr := assertguard(t, c.args...); code != c.want {
			t.Errorf("%q: code=%d want=%d %s", c.args, code, c.want, stderr)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("닫힘") }

func TestCheckStdoutError(t *testing.T) {
	repo(t, base, base)
	var stderr bytes.Buffer
	if code := run(t.Context(), []string{"check", "--base", "HEAD", "--head", "HEAD"}, failingWriter{}, &stderr); code != exitStore {
		t.Errorf("code=%d %s", code, stderr.String())
	}
}

// fakeAPI는 PR 1의 응답을 흉내 내고 받은 요청 수를 센다. status가 0이 아니면 그 상태로만 답한다.
func fakeAPI(t *testing.T, status int, labels string) *atomic.Int32 {
	t.Helper()
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(head))
	calls := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		body := fmt.Sprintf(`{"user":{"login":"author"},"head":{"sha":%q,"ref":"x","repo":{"full_name":"o/r"}},"labels":%s}`, sha, labels)
		switch r.URL.Path {
		case "/repos/o/r/activity":
			body = fmt.Sprintf(`[{"after":%q,"timestamp":"2026-01-01T00:00:00Z","actor":{"login":"author"}}]`, sha)
		case "/repos/o/r/issues/1/events":
			body = `[{"event":"labeled","created_at":"2026-01-01T00:00:01Z","performed_via_github_app":null,` +
				`"actor":{"login":"owner","type":"User"},"label":{"name":"단언-승인"}}]`
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	t.Setenv("GITHUB_API_URL", server.URL)
	t.Setenv("GITHUB_TOKEN", "")
	return calls
}

const approvalLabels = `[{"name":"단언-승인"}]`

func runGate(t *testing.T, summary string) (code int, stdout, stderr string) {
	t.Helper()
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return assertguard(t, "gate", "--repo", "o/r", "--pr", "1", "--base", "HEAD~1",
		"--head", strings.TrimSpace(string(head)), "--summary", summary)
}

func TestGateNoViolation(t *testing.T) {
	repo(t, base, base+"await page.reload();\n")
	calls := fakeAPI(t, http.StatusInternalServerError, "[]")
	summary := filepath.Join(t.TempDir(), "s.md")
	code, stdout, stderr := runGate(t, summary)
	if code != exitOK || stdout != "통과: 위반 없음\n" || calls.Load() != 0 {
		t.Errorf("code=%d calls=%d stdout=%q stderr=%q", code, calls.Load(), stdout, stderr)
	}
	if data, err := os.ReadFile(summary); err != nil || !strings.Contains(string(data), "### 확인 목록 1건") {
		t.Errorf("summary=%s err=%v", data, err)
	}
}

func TestGateVerdicts(t *testing.T) {
	for _, c := range []struct {
		name            string
		status          int
		labels          string
		code            int
		output, summary string
	}{
		{"approved", 0, approvalLabels, exitOK, `통과: "owner"가 승인함`, "결과: 승인됨"},
		{"not_approved", 0, "[]", exitFail, "라벨을 떼고 다시 달 것", "결과: 승인 없음"},
		{"forbidden", http.StatusForbidden, approvalLabels, exitUndecidable, "403", "결과: 확인 실패"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo(t, base, "await expect(a).toBe(2);\n")
			fakeAPI(t, c.status, c.labels)
			summary := filepath.Join(t.TempDir(), "s.md")
			code, stdout, stderr := runGate(t, summary)
			if code != c.code || !strings.Contains(stdout+stderr, c.output) || !strings.Contains(stderr, "위반 assertion_changed") {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if data, err := os.ReadFile(summary); err != nil || !strings.Contains(string(data), c.summary) {
				t.Errorf("summary=%s err=%v", data, err)
			}
		})
	}
}

func TestGateAPIError(t *testing.T) {
	repo(t, base, "await expect(a).toBe(2);\n")
	fakeAPI(t, http.StatusInternalServerError, approvalLabels)
	code, stdout, stderr := runGate(t, "")
	if code != exitUndecidable || stdout != "" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestGateExitCodes(t *testing.T) {
	repo(t, base, base)
	missing := filepath.Join(t.TempDir(), "none", "s.md")
	ok := []string{"gate", "--repo", "o/r", "--pr", "1", "--base", "HEAD~1", "--head", "HEAD"}
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"gate"}, exitUsage},
		{append(slices.Clone(ok), "extra"), exitUsage},
		{append(slices.Clone(ok), "--repo", "o/r/../x"), exitUsage},
		{append(slices.Clone(ok), "--repo", "o/."), exitUsage},
		{append(slices.Clone(ok), "--repo", "o/.."), exitUsage},
		{append(slices.Clone(ok), "--repo", "o/.github"), exitOK},
		{append(slices.Clone(ok), "--pr", "0"), exitUsage},
		{append(slices.Clone(ok), "--base", ""), exitUsage},
		{append(slices.Clone(ok), "--head", ""), exitUsage},
		{append(slices.Clone(ok), "--head", "nope"), exitUndecidable},
		{append(slices.Clone(ok), "--summary", missing), exitStore},
	} {
		if code, _, stderr := assertguard(t, c.args...); code != c.want {
			t.Errorf("%q: code=%d want=%d stderr=%q", c.args, code, c.want, stderr)
		}
	}
}
