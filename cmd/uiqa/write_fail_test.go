//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// fileLimitEnv가 있으면 테스트 바이너리는 테스트 대신 그 바이트 상한에서 명령 하나를 실행한다.
const fileLimitEnv = "UIQA_TEST_FILE_LIMIT"

// exitLimitSetup은 명령을 실행하기 전의 실패다. uiqa의 종료 코드와 겹치지 않는다.
const exitLimitSetup = 125

func TestMain(m *testing.M) {
	if limit, ok := os.LookupEnv(fileLimitEnv); ok {
		// m.Run을 부르지 않으므로 go test의 testlog.txt를 쓰지 않는다.
		os.Exit(runLimited(limit, os.Args[1:]))
	}
	m.Run()
}

// runLimited는 이 프로세스에 상한을 걸고 args의 명령을 실행한다.
func runLimited(text string, args []string) (code int) {
	fail := func(err error) int {
		_, _ = fmt.Fprintf(os.Stderr, "파일 크기 상한: %v\n", err)
		return exitLimitSetup
	}
	n, err := strconv.ParseUint(text, 10, 63)
	if err != nil {
		return fail(err)
	}
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		return fail(err)
	}
	// 부모가 상한을 건 채로 이 프로세스를 띄우면 부모의 testlog.txt도 상한에 걸린다.
	if old.Cur <= n {
		return fail(fmt.Errorf("부모에게서 받은 값이 이미 %d바이트", old.Cur))
	}
	limited := old
	limited.Cur = n
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited); err != nil {
		return fail(err)
	}
	// go test -cover의 바이너리는 끝날 때 커버리지 파일을 쓴다.
	defer func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			code = fail(err)
		}
	}()
	if len(args) > 0 && args[0] == "weekly" {
		return weeklyReport(args[1:], os.Stdout, os.Stderr, weekEnd)
	}
	return run(context.Background(), args, os.Stdout, os.Stderr)
}

func fileLimit(t *testing.T) syscall.Rlimit {
	t.Helper()
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	return limit
}

// execLimited는 n바이트를 넘는 파일 쓰기가 실패하는 하위 프로세스에서 명령을 실행한다.
func execLimited(t *testing.T, n int64, args ...string) (int, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd := osexec.CommandContext(t.Context(), self, args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", fileLimitEnv, n))
	cmd.Stderr = &stderr
	before := fileLimit(t)
	err = cmd.Run()
	if after := fileLimit(t); after != before {
		t.Errorf("테스트 프로세스의 상한이 %+v에서 %+v로 바뀜", before, after)
	}
	var exit *osexec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), stderr.String()
}

// wantWriteFailure는 명령이 상한 때문에 message로 끝났는지 확인한다.
func wantWriteFailure(t *testing.T, code int, stderr, message string) {
	t.Helper()
	if code != exitStore {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	if !strings.HasPrefix(stderr, message+": ") || !strings.Contains(stderr, syscall.EFBIG.Error()) ||
		strings.Count(stderr, "\n") != 1 {
		t.Errorf("표준 오류 %q, 기대 %q와 %q가 든 한 줄", stderr, message, syscall.EFBIG.Error())
	}
}

// noOutput은 path와 그 폴더의 임시 파일이 없는지 확인한다.
func noOutput(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s가 남음: %v", path, err)
	}
	left, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".new-*"))
	if err != nil || len(left) > 0 {
		t.Errorf("임시 파일이 남음: %v %v", left, err)
	}
}

func TestWeeklyCommandWriteFailure(t *testing.T) {
	weekFolder(t)
	const out = "docs/reports/2026-W50.md"
	code, stderr := execLimited(t, 10, "weekly", "--week", "2026-W50", "--runs", "runs", "--out", out)
	wantWriteFailure(t, code, stderr, "보고를 쓰지 못함")
	noOutput(t, out)

	// 남은 파일이 없으므로 그대로 다시 실행할 수 있다.
	if code, _, stderr := weeklyAt(weekEnd, "--out", out); code != exitOK {
		t.Fatalf("다시 실행: 종료 코드 %d: %s", code, stderr)
	}
	if info, err := os.Stat(out); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("보고 권한: %v %v", info, err)
	}
}

func TestMutateCommandWriteFailure(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, openPath, openExpect)
	code, stderr := execLimited(t, 10, "mutate", "--run", "r1")
	wantWriteFailure(t, code, stderr, "결과를 쓰지 못함")
	noOutput(t, "out/r1/mutation.json")
}

func TestMutateCommandDocWriteFailure(t *testing.T) {
	// 뒤집은 것이 없으면 mutation.json이 문서보다 작아, 그 사이의 상한에서 문서 쓰기만 실패한다.
	judgeRun(t, openLine)
	args := []string{"mutate", "--run", "r1", "--doc", "mutation.md"}
	if code, _, stderr := exec(args...); code != exitUndecidable {
		t.Fatalf("상한 없이: 종료 코드 %d: %s", code, stderr)
	}
	size := func(path string) int64 {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	limit, docSize := size("out/r1/mutation.json"), size("mutation.md")
	if docSize <= limit {
		t.Fatalf("문서 %d바이트가 mutation.json %d바이트보다 크지 않음", docSize, limit)
	}
	for _, path := range []string{"out/r1/mutation.json", "mutation.md"} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}

	code, stderr := execLimited(t, limit, args...)
	wantWriteFailure(t, code, stderr, "문서를 쓰지 못함")
	if got := size("out/r1/mutation.json"); got != limit {
		t.Errorf("mutation.json %d바이트, 기대 %d", got, limit)
	}
	noOutput(t, "mutation.md")
}
