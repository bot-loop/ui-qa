// Package guard는 보호 경로의 단언·skip 변경을 규칙으로 검사한다.
// 계약은 docs/design/v0.1.md의 #3 절.
package guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Files는 저장소 기준 경로 → 내용이다.
type Files map[string][]byte

const (
	casesDir   = "tc/"
	casesDoc   = "tc/README.md"
	testsDir   = "e2e/tests/"
	expectDir  = "e2e/expect/"
	configFile = "e2e/playwright.config.ts"
	// Playwright는 이 파일의 compilerOptions.paths로 '@playwright/test'를 다른 파일로 바꿔 읽는다.
	tsconfigFile = "e2e/tsconfig.json"
	// 아래 파일은 npm ci가 '@playwright/test' 자리에 무엇을 설치할지, Node가 그 이름을 무엇으로 풀지 정한다.
	packageFile = "e2e/package.json"
	lockFile    = "e2e/package-lock.json"
	// npm은 package-lock.json보다 이 파일을 먼저 읽는다.
	shrinkwrapFile = "e2e/npm-shrinkwrap.json"
	// node-options와 script-shell은 npx playwright보다 먼저 다른 코드를 실행한다.
	npmrcFile = "e2e/.npmrc"
	// package.json에 install 스크립트가 없어도 npm ci가 이 파일로 node-gyp을 돌리고, <!(명령)을 실행한다.
	gypFile = "e2e/binding.gyp"
	// workspaces에 e2e를 넣으면 e2e/에서 실행한 npm ci가 루트의 잠금 파일로 설치한다.
	rootPackageFile = "package.json"
)

func protected(name string) bool {
	return strings.HasPrefix(name, testsDir) || strings.HasPrefix(name, expectDir) || isConfig(name)
}

func isConfig(name string) bool {
	switch name {
	case configFile, tsconfigFile, packageFile, lockFile, shrinkwrapFile, npmrcFile, gypFile, rootPackageFile:
		return true
	}
	return false
}

// gitCommand는 사용자·시스템 설정과 replace ref의 영향을 받지 않는 git 명령을 만든다.
func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1")
	return cmd
}

func git(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := gitCommand(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// ResolveCommit은 rev가 가리키는 커밋의 해시를 돌려준다.
func ResolveCommit(ctx context.Context, repoDir, rev string) (string, error) {
	return resolveCommit(ctx, repoDir, rev)
}

// resolveCommit은 옵션으로 해석될 수 있는 입력을 커밋 해시로 바꾼다.
func resolveCommit(ctx context.Context, repoDir, rev string) (string, error) {
	out, err := git(ctx, repoDir, nil, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("커밋 %q를 찾지 못함: %w", rev, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// MergeBase는 base와 head의 공통 조상 커밋을 돌려준다.
func MergeBase(ctx context.Context, repoDir, base, head string) (string, error) {
	b, err := resolveCommit(ctx, repoDir, base)
	if err != nil {
		return "", err
	}
	h, err := resolveCommit(ctx, repoDir, head)
	if err != nil {
		return "", err
	}
	out, err := git(ctx, repoDir, nil, "merge-base", b, h)
	if err != nil {
		return "", fmt.Errorf("공통 조상이 없음: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// LoadCommit은 커밋의 e2e/ 전체를 읽는다. 보호 경로는 Check가 거른다. 심볼릭 링크와 서브모듈은 오류다.
func LoadCommit(ctx context.Context, repoDir, commit string) (Files, error) {
	return loadTree(ctx, repoDir, commit, "e2e")
}

// loadTree는 커밋에서 paths의 파일과 폴더 아래 파일 전체를 읽는다.
func loadTree(ctx context.Context, repoDir, commit string, paths ...string) (Files, error) {
	hash, err := resolveCommit(ctx, repoDir, commit)
	if err != nil {
		return nil, err
	}
	args := append([]string{"ls-tree", "-r", "-z", "--full-tree", hash, "--"}, paths...)
	out, err := git(ctx, repoDir, nil, args...)
	if err != nil {
		return nil, err
	}
	var names []string
	var ids strings.Builder
	for _, entry := range strings.Split(string(out), "\x00") {
		if entry == "" {
			continue
		}
		meta, name, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("ls-tree 출력을 해석하지 못함: %q", entry)
		}
		if fields[0] != "100644" && fields[0] != "100755" {
			return nil, fmt.Errorf("심볼릭 링크나 서브모듈은 허용하지 않음: %q (mode %s)", name, fields[0])
		}
		names = append(names, name)
		ids.WriteString(fields[2] + "\n")
	}
	files := Files{}
	if len(names) == 0 {
		return files, nil
	}
	blobs, err := git(ctx, repoDir, strings.NewReader(ids.String()), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		header, rest, ok := bytes.Cut(blobs, []byte("\n"))
		fields := strings.Fields(string(header))
		if !ok || len(fields) != 3 || fields[1] != "blob" {
			return nil, fmt.Errorf("%q의 내용을 읽지 못함: %q", name, header)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 || size >= len(rest) {
			return nil, fmt.Errorf("%q의 크기가 잘못됨: %q", name, header)
		}
		files[name] = rest[:size]
		blobs = rest[size+1:]
	}
	return files, nil
}

// LoadDir은 root 아래 e2e/ 전체를 읽는다. 건너뛰는 폴더가 없고 심볼릭 링크는 오류다.
func LoadDir(root string) (Files, error) {
	files := Files{}
	top := filepath.Join(root, "e2e")
	if _, err := os.Lstat(top); errors.Is(err, fs.ErrNotExist) {
		return files, nil
	}
	err := filepath.WalkDir(top, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("심볼릭 링크나 특수 파일은 허용하지 않음: %q", name)
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)], err = os.ReadFile(name)
		return err
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}
