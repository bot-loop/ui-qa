//go:build unix

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// limitFileSize는 fn이 도는 동안 n바이트를 넘는 파일 쓰기를 실패하게 한다.
func limitFileSize(t *testing.T, n uint64, fn func()) {
	t.Helper()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	limited := old
	limited.Cur = n
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			t.Fatal(err)
		}
	}()
	fn()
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
	var code int
	var stderr string
	limitFileSize(t, 10, func() { code, _, stderr = weeklyAt(weekEnd, "--out", out) })
	if code != exitStore {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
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
	var code int
	var stderr string
	limitFileSize(t, 10, func() { code, _, stderr = exec("mutate", "--run", "r1") })
	if code != exitStore {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	noOutput(t, "out/r1/mutation.json")
}

func TestMutateCommandDocWriteFailure(t *testing.T) {
	// 뒤집은 것이 없으면 mutation.json이 문서보다 작아, 그 사이의 상한에서 문서 쓰기만 실패한다.
	judgeRun(t, openLine)
	mutateDoc := func() (int, string) {
		code, _, stderr := exec("mutate", "--run", "r1", "--doc", "mutation.md")
		return code, stderr
	}
	if code, stderr := mutateDoc(); code != exitUndecidable {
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

	var code int
	var stderr string
	limitFileSize(t, uint64(limit), func() { code, stderr = mutateDoc() })
	if code != exitStore {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	if got := size("out/r1/mutation.json"); got != limit {
		t.Errorf("mutation.json %d바이트, 기대 %d", got, limit)
	}
	noOutput(t, "mutation.md")
}
