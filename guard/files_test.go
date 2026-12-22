package guard

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
	} {
		t.Setenv(k, v)
	}
	r := repo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) write(name, content string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit() string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

func TestLoadCommitMergeBase(t *testing.T) {
	r := newRepo(t)
	r.write("e2e/tests/a.spec.ts", "a\n")
	r.write("other.txt", "x\n")
	fork := r.commit()
	r.git("checkout", "-q", "-b", "pr")
	r.write("e2e/tests/b.spec.ts", "b\n\n")
	head := r.commit()
	r.git("checkout", "-q", "main")
	r.write("e2e/tests/a.spec.ts", "main\n")
	r.commit()

	got, err := MergeBase(t.Context(), r.dir, "main", head)
	if err != nil || got != fork {
		t.Fatalf("MergeBase = %q, %v, want %q", got, err, fork)
	}
	files, err := LoadCommit(t.Context(), r.dir, head)
	if err != nil {
		t.Fatal(err)
	}
	if names := slices.Sorted(maps.Keys(files)); !slices.Equal(names, []string{"e2e/tests/a.spec.ts", "e2e/tests/b.spec.ts"}) ||
		string(files["e2e/tests/a.spec.ts"]) != "a\n" || string(files["e2e/tests/b.spec.ts"]) != "b\n\n" {
		t.Errorf("files = %q", files)
	}
	for _, rev := range []string{"nope", "--all", head + ":e2e"} {
		if _, err := LoadCommit(t.Context(), r.dir, rev); err == nil {
			t.Errorf("%q: 오류가 없음", rev)
		}
		if _, err := MergeBase(t.Context(), r.dir, rev, head); err == nil {
			t.Errorf("base %q: 오류가 없음", rev)
		}
	}
}

func TestLoadCommitSymlink(t *testing.T) {
	r := newRepo(t)
	r.write("e2e/tests/a.spec.ts", "a\n")
	if err := os.Symlink("a.spec.ts", filepath.Join(r.dir, "e2e/tests/b.spec.ts")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCommit(t.Context(), r.dir, r.commit()); err == nil {
		t.Error("심볼릭 링크를 읽음")
	}
}

func TestLoadCommitSubmodule(t *testing.T) {
	r := newRepo(t)
	r.write("e2e/tests/a.spec.ts", "a\n")
	first := r.commit()
	r.git("update-index", "--add", "--cacheinfo", "160000,"+first+",e2e/sub")
	r.git("commit", "-q", "-m", "sub")
	if _, err := LoadCommit(t.Context(), r.dir, "HEAD"); err == nil {
		t.Error("서브모듈을 읽음")
	}
}

func TestLoadDir(t *testing.T) {
	r := repo{t, t.TempDir()}
	if files, err := LoadDir(r.dir); err != nil || len(files) != 0 {
		t.Fatalf("빈 폴더: %q, %v", files, err)
	}
	r.write("e2e/tests/a.spec.ts", "a\n")
	r.write("e2e/node_modules/x/index.js", "x\n")
	r.write("outside.txt", "o\n")
	files, err := LoadDir(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if names := slices.Sorted(maps.Keys(files)); !slices.Equal(names, []string{"e2e/node_modules/x/index.js", "e2e/tests/a.spec.ts"}) {
		t.Errorf("files = %q", names)
	}
}

func TestLoadDirSymlink(t *testing.T) {
	for _, link := range []string{"e2e/tests/b.spec.ts", "e2e/expect", "e2e"} {
		r := repo{t, t.TempDir()}
		r.write("real/a.spec.ts", "a\n")
		p := filepath.Join(r.dir, link)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(r.dir, "real")
		if strings.HasSuffix(link, ".ts") { // 파일을 가리키는 링크는 따라 읽으면 성공한다
			target = filepath.Join(target, "a.spec.ts")
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadDir(r.dir); err == nil {
			t.Errorf("%s: 심볼릭 링크를 읽음", link)
		}
	}
}
