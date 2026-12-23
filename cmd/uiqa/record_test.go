package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const spansPath = "out/spans.jsonl"

// recordArgs는 필수 인자를 채운 record 호출이다.
func recordArgs(extra ...string) []string {
	return append([]string{"record", "--run", "r1", "--trigger", "human", "--bot-version", "abc123", "--repository", "o/r"}, extra...)
}

// judged는 judge가 쓴 모양의 결과 파일이 있는 폴더로 옮긴다.
func judged(t *testing.T, results ...map[string]any) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeResultsFile(t, results...)
}

func writeResultsFile(t *testing.T, results ...map[string]any) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"run_id": "r1", "results": results})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "out/r1/results.json", string(data))
}

func result(tc, verdict string) map[string]any {
	return map[string]any{"tc": tc, "verdict": verdict, "screen_status": "passed", "duration_ms": 10}
}

func spans(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		var s map[string]any
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		out = append(out, s)
	}
	return out
}

func noSpans(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(spansPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s가 있음: %v", spansPath, err)
	}
}

func TestRecordCommand(t *testing.T) {
	judged(t, result("demo-open", "needs_check"), result("demo-order", "fail"))
	code, stdout, stderr := exec(recordArgs("--output-base", "out/r1")...)
	if code != exitOK || !strings.Contains(stdout, "span 2개") {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	got := spans(t, spansPath)
	if len(got) != 2 || got[0]["bot.task_key"] != "ui-qa/demo-open" || got[1]["bot.task_key"] != "ui-qa/demo-order" ||
		got[0]["bot.execution_status"] != "undecidable" || got[1]["bot.execution_status"] != "success" ||
		got[0]["bot.output_ref"] != "out/r1/demo-open" || got[0]["bot.uiqa.run_id"] != "r1" || got[1]["bot.uiqa.run_id"] != "r1" || got[0]["bot.uiqa.assertguard"] != "not_run" {
		t.Errorf("span %v", got)
	}
}

func TestRecordCommandUsage(t *testing.T) {
	judged(t, result("demo-open", "pass"))
	for name, args := range map[string][]string{
		"no_run":          {"record", "--trigger", "human", "--bot-version", "a", "--repository", "o/r"},
		"no_trigger":      {"record", "--run", "r1", "--bot-version", "a", "--repository", "o/r"},
		"bad_trigger":     recordArgs("--trigger", "cron"),
		"no_bot_version":  recordArgs("--bot-version", ""),
		"no_repository":   recordArgs("--repository", ""),
		"negative_pr":     recordArgs("--pr", "-1"),
		"base_only":       recordArgs("--base", "HEAD"),
		"head_only":       recordArgs("--head", "HEAD"),
		"extra":           recordArgs("extra"),
		"empty_out":       recordArgs("--out", ""),
		"bad_run":         recordArgs("--run", "../x"),
		"bad_pr_argument": recordArgs("--pr", "x"),
	} {
		t.Run(name, func(t *testing.T) {
			if code, _, _ := exec(args...); code != exitUsage {
				t.Errorf("종료 코드 %d", code)
			}
			noSpans(t)
		})
	}
}

func TestRecordCommandInvalidSpan(t *testing.T) {
	negative := result("demo-order", "pass")
	negative["duration_ms"] = -1
	for name, bad := range map[string]map[string]any{
		"validate": negative,
		"verdict":  result("demo-order", "ok"),
		"empty":    {},
	} {
		t.Run(name, func(t *testing.T) {
			// 앞의 결과가 맞아도 한 줄도 쓰지 않는다.
			judged(t, result("demo-open", "pass"), bad)
			code, _, stderr := exec(recordArgs()...)
			if code != exitStore || !strings.Contains(stderr, "span을 만들지 못함") {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			noSpans(t)
		})
	}
}

func TestRecordCommandWriteError(t *testing.T) {
	judged(t, result("demo-open", "pass"))
	if code, _, stderr := exec(recordArgs("--out", "out/r1")...); code != exitStore {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

func TestRecordCommandNoResults(t *testing.T) {
	for name, content := range map[string]string{
		"no_file":   "",
		"broken":    "{",
		"other_run": `{"run_id":"r2","results":[{"tc":"demo-open","verdict":"pass"}]}`,
		"no_tc":     `{"run_id":"r1","results":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if content != "" {
				writeFile(t, "out/r1/results.json", content)
			}
			code, _, stderr := exec(recordArgs()...)
			if code != exitUndecidable {
				t.Fatalf("종료 코드 %d: %s", code, stderr)
			}
			got := spans(t, spansPath)
			if len(got) != 1 || got[0]["bot.task_key"] != "ui-qa/run" || got[0]["bot.execution_status"] != "failure" ||
				got[0]["bot.uiqa.reason"] != "no_results" {
				t.Errorf("span %v", got)
			}
		})
	}
}

// ci.yml의 「실행 기록」 단계를 그대로 실행한다. 첫 record가 실패해도 다시 실행분의 span은 남고 단계는 실패다.
func TestRecordStepKeepsRerunSpan(t *testing.T) {
	ci, err := os.ReadFile("../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, step, ok := strings.Cut(strings.ReplaceAll(string(ci), "\r\n", "\n"), "\n      - name: 실행 기록\n")
	step, _, _ = strings.Cut(step, "\n      - ")
	_, script, found := strings.Cut(step, "\n        run: |\n")
	if !ok || !found {
		t.Fatal("ci.yml에 실행 기록 단계의 run이 없음")
	}
	// go run ./cmd/uiqa 자리에는 지금 코드로 빌드한 uiqa를 둔다.
	bin := t.TempDir()
	uiqa := filepath.Join(bin, "uiqa")
	if out, err := osexec.Command("go", "build", "-o", uiqa, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	fake := "#!/bin/sh\n[ \"$1 $2\" = \"run ./cmd/uiqa\" ] || exit 99\nshift 2\nexec \"$UIQA_BIN\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}

	// 원래 실행의 결과는 span을 만들 수 없는 값이라 첫 record가 한 줄도 쓰지 않고 실패한다.
	judged(t)
	writeFile(t, "out/r1/results.json", `{"run_id":"r1","results":[{"tc":"demo-open","verdict":"ok"}]}`)
	writeFile(t, "out/r1-r1/results.json",
		`{"run_id":"r1-r1","results":[{"tc":"demo-open","verdict":"pass","screen_status":"passed","duration_ms":10}]}`)

	cmd := osexec.Command("bash", "-e", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "UIQA_BIN="+uiqa,
		"UIQA_RUN_ID=r1", "TRIGGER=human", "GITHUB_SHA=abc123", "GITHUB_REPOSITORY=o/r",
		"PR_NUMBER=", "BASE_SHA=", "HEAD_SHA=", "ARTIFACT_URL=https://example.com/a")
	out, err := cmd.CombinedOutput()
	var exit *osexec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != exitStore {
		t.Fatalf("단계 결과 %v: %s", err, out)
	}
	got := spans(t, spansPath)
	if len(got) != 1 || got[0]["bot.uiqa.run_id"] != "r1-r1" {
		t.Errorf("span %v", got)
	}
}

// specRepo는 spec을 head로 바꾼 커밋과 판정 결과가 있는 저장소로 옮긴다.
func specRepo(t *testing.T, head string) {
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
		if out, err := osexec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	spec := filepath.Join("e2e", "tests", "a.spec.ts")
	for _, content := range []string{"await expect(a).toBe(1);\n", head} {
		writeFile(t, spec, content)
		git("add", "-A")
		git("commit", "-q", "--allow-empty", "-m", "c")
	}
	writeResultsFile(t, result("demo-open", "pass"))
}

// headSHA는 작업 폴더 저장소의 HEAD 커밋 해시다.
func headSHA(t *testing.T) string {
	t.Helper()
	out, err := osexec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// --head가 이름이어도 bot.review_sha에는 40자 커밋 해시를 남긴다.
func TestRecordCommandResolvesHead(t *testing.T) {
	for _, head := range []string{"HEAD", "main"} {
		t.Run(head, func(t *testing.T) {
			specRepo(t, "await expect(a).toBe(1);\n")
			code, _, stderr := exec(recordArgs("--pr", "3", "--base", "HEAD~1", "--head", head)...)
			if code != exitOK {
				t.Fatalf("종료 코드 %d: %s", code, stderr)
			}
			got := spans(t, spansPath)
			sha, _ := got[0]["bot.review_sha"].(string)
			if len(sha) != 40 || sha != headSHA(t) {
				t.Errorf("bot.review_sha %q", sha)
			}
		})
	}
}

// 단언 검사를 하지 못하면 TC마다 failure span을 남기고 3으로 끝난다. 해석하지 못한 --head는 남기지 않는다.
func TestRecordCommandAssertguardError(t *testing.T) {
	for name, c := range map[string]struct {
		base, head string
		resolved   bool
	}{
		"bad_base": {"no-such-commit", "HEAD", true},
		"bad_head": {"HEAD~1", "no-such-commit", false},
	} {
		t.Run(name, func(t *testing.T) {
			specRepo(t, "await expect(a).toBe(1);\n")
			writeResultsFile(t, result("demo-open", "pass"), result("demo-order", "fail"))
			code, _, stderr := exec(recordArgs("--pr", "3", "--base", c.base, "--head", c.head)...)
			if code != exitUndecidable || !strings.Contains(stderr, "단언 검사를 하지 못함") {
				t.Fatalf("종료 코드 %d: %s", code, stderr)
			}
			got := spans(t, spansPath)
			if len(got) != 2 {
				t.Fatalf("span %v", got)
			}
			var want any
			if c.resolved {
				want = headSHA(t)
			}
			for i, verdict := range []string{"pass", "fail"} {
				if got[i]["bot.execution_status"] != "failure" || got[i]["bot.uiqa.assertguard"] != "error" ||
					got[i]["bot.uiqa.verdict"] != verdict || got[i]["bot.review_sha"] != want {
					t.Errorf("span %v", got[i])
				}
			}
		})
	}
	t.Run("no_results", func(t *testing.T) {
		specRepo(t, "await expect(a).toBe(1);\n")
		writeFile(t, "out/r1/results.json", "{")
		code, _, stderr := exec(recordArgs("--base", "no-such-commit", "--head", "HEAD")...)
		if code != exitUndecidable {
			t.Fatalf("종료 코드 %d: %s", code, stderr)
		}
		got := spans(t, spansPath)
		if len(got) != 1 || got[0]["bot.execution_status"] != "failure" || got[0]["bot.uiqa.assertguard"] != "error" ||
			got[0]["bot.uiqa.reason"] != "no_results" {
			t.Errorf("span %v", got)
		}
	})
}

func TestRecordCommandAssertguard(t *testing.T) {
	for name, c := range map[string]struct{ head, want string }{
		"pass":      {"await expect(a).toBe(1);\n", "pass"},
		"violation": {"await expect(a).toBe(2);\n", "violation"},
	} {
		t.Run(name, func(t *testing.T) {
			specRepo(t, c.head)
			code, _, stderr := exec(recordArgs("--pr", "3", "--base", "HEAD~1", "--head", "HEAD")...)
			if code != exitOK {
				t.Fatalf("종료 코드 %d: %s", code, stderr)
			}
			got := spans(t, spansPath)
			if len(got) != 1 || got[0]["bot.uiqa.assertguard"] != c.want || got[0]["bot.pr_number"] != 3.0 ||
				got[0]["bot.review_sha"] != headSHA(t) || got[0]["bot.repository"] != "o/r" {
				t.Errorf("span %v", got)
			}
		})
	}
	t.Run("case_approved", func(t *testing.T) {
		specRepo(t, "await expect(a).toBe(1);\n")
		writeFile(t, "tc/demo-order.yaml", "status: approved\n")
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "tc"}} {
			if out, err := osexec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		code, _, stderr := exec(recordArgs("--base", "HEAD~1", "--head", "HEAD")...)
		if code != exitOK {
			t.Fatalf("종료 코드 %d: %s", code, stderr)
		}
		if got := spans(t, spansPath); len(got) != 1 || got[0]["bot.uiqa.assertguard"] != "violation" {
			t.Errorf("span %v", got)
		}
	})
}
