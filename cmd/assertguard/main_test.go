package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
