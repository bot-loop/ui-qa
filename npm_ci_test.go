package uiqa

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// npmCITestFile은 막는 사례를 담은 이 파일이다. 검사에서 통째로 뺀다.
const npmCITestFile = "npm_ci_test.go"

// bareNpmCI는 옵션 없는 npm ci의 동작을 설명하는 문구다. 실행하라고 적은 명령은 넣지 않는다.
var bareNpmCI = map[string][]string{
	"README.md": {"덮어쓰면 `npm ci` 뒤 틀린 seed 단언이 통과하고"},
	"docs/design/v0.1.md": {
		"아래 변경을 넣고 `npm ci`를 하면 틀린 단언이 통과함",
		"스크립트가 없어도 `npm ci`가 `node-gyp rebuild`를 실행하고",
		"`e2e/`의 `npm ci`가 루트 잠금 파일로 설치",
	},
	"guard/files.go": {
		"아래 파일은 npm ci가 '@playwright/test' 자리에",
		"스크립트가 없어도 npm ci가 이 파일로 node-gyp을 돌리고",
		"e2e/에서 실행한 npm ci가 루트의 잠금 파일로 설치한다",
	},
}

var (
	// npm과 ci 사이의 옵션, 줄 잇기, ci의 별칭도 찾는다.
	npmCI = npmCommand(ciVerbs)
	// 문서에서는 ci가 아닌 설치 명령도 찾는다. 긴 이름을 앞에 둬 install-test가 install에서 끊기지 않게 한다.
	npmAnyInstall = npmCommand(`install-ci-test|install-test|clean-install-test|` + ciVerbs +
		`|install|isntall|isntal|isnta|isnt|instal|insta|inst|ins|in|i|add|cit|sit|it|` +
		`update|upgrade|udpate|up|dedupe|ddp|link|ln|rebuild|rb|audit[\s\\]+fix`)
	// 옵션은 명령 바로 뒤에 둔다. 주석이나 다음 명령에 있는 옵션은 효력이 없다.
	ignoresScripts = regexp.MustCompile(`^ --ignore-scripts(?:[^\w=-]|$)`)
	// 뒤에 오는 반대 옵션이 앞의 --ignore-scripts를 이긴다.
	allowsScripts = regexp.MustCompile(`--no-ignore-scripts\b|--ignore-scripts(?:=|[\s\\]+)["']?false\b`)
)

// ciVerbs는 npm ci와 별칭이다.
const ciVerbs = `clean-install|install-clean|isntall-clean|ci|ic`

func npmCommand(verbs string) *regexp.Regexp {
	return regexp.MustCompile(`\bnpm(?:[\s\\]+-[^\s\\]+(?:[\s\\]+[^\s\\-][^\s\\]*)?)*[\s\\]+(?:` + verbs + `)\b`)
}

// installCommand는 name에서 찾을 설치 명령이다. 문서(.md)의 명령은 사람이 복사해 실행하므로 모든 설치 명령을 찾는다.
// 코드는 막는 사례와 설명에 다른 설치 명령을 적으므로 npm ci만 찾는다.
func installCommand(name string) *regexp.Regexp {
	if strings.EqualFold(filepath.Ext(name), ".md") {
		return npmAnyInstall
	}
	return npmCI
}

// unsafeInstall은 command에 걸리고 설치 스크립트를 막지 않는 명령을 "줄 번호: 줄"로 돌려준다.
// exempt의 문구는 정확히 한 번 있어야 하고 검사에서 뺀다.
func unsafeInstall(command *regexp.Regexp, text string, exempt []string) []string {
	var found []string
	for _, e := range exempt {
		if n := strings.Count(text, e); n != 1 {
			found = append(found, fmt.Sprintf("예외 문구가 한 번이 아니라 %d번 있음: %s", n, e))
		}
		// 줄 번호를 지키고 앞뒤 글자가 이어지지 않게 한다.
		text = strings.ReplaceAll(text, e, "|")
	}
	report := func(at int) {
		start := strings.LastIndexByte(text[:at], '\n') + 1
		line, _, _ := strings.Cut(text[start:], "\n")
		found = append(found, fmt.Sprintf("%d: %s", strings.Count(text[:at], "\n")+1, line))
	}
	for _, m := range command.FindAllStringIndex(text, -1) {
		if !ignoresScripts.MatchString(text[m[1]:]) {
			report(m[0])
		}
	}
	for _, m := range allowsScripts.FindAllStringIndex(text, -1) {
		report(m[0])
	}
	return found
}

func unsafeNpmCI(text string, exempt []string) []string {
	return unsafeInstall(npmCI, text, exempt)
}

// unsafeInFile은 추적 파일 name의 내용에서 설치 스크립트를 막지 않는 명령을 돌려준다.
func unsafeInFile(name, text string) []string {
	return unsafeInstall(installCommand(name), text, bareNpmCI[name])
}

// 문서와 이슈 초안의 명령은 사람이 복사해 자기 컴퓨터에서 실행한다.
func TestTrackedNpmCIIgnoresScripts(t *testing.T) {
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Fatalf("추적 파일 목록을 읽지 못함: %v", err)
	}
	// 색인 파일을 읽어야 추적 파일이 늘었을 때 go test가 캐시한 결과를 쓰지 않는다.
	index, err := exec.Command("git", "rev-parse", "--git-path", "index").Output()
	if err != nil {
		t.Fatalf("색인 경로를 읽지 못함: %v", err)
	}
	if _, err := os.ReadFile(strings.TrimSpace(string(index))); err != nil {
		t.Fatal(err)
	}
	files := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for _, name := range []string{npmCITestFile, "README.md", "docs/agents.md", "issuedraft/body.go", ciPath} {
		if !slices.Contains(files, name) {
			t.Errorf("추적 파일 목록에 %s가 없음", name)
		}
	}
	for name := range bareNpmCI {
		if !slices.Contains(files, name) {
			t.Errorf("예외를 적은 %s가 추적 파일이 아님", name)
		}
	}
	for _, name := range files {
		if name == npmCITestFile {
			continue
		}
		b, err := os.ReadFile(filepath.FromSlash(name))
		if err != nil {
			t.Error(err)
			continue
		}
		for _, p := range unsafeInFile(name, string(b)) {
			t.Errorf("%s:%s\n설치 명령 바로 뒤에 --ignore-scripts를 붙임", name, p)
		}
	}
}

func TestUnsafeNpmCI(t *testing.T) {
	for _, text := range []string{
		"npm ci --ignore-scripts",
		"npm ci --ignore-scripts\nnpx playwright test",
		"(cd e2e && npm ci --ignore-scripts)",
		"`npm ci --ignore-scripts`",
		`"npm ci --ignore-scripts"`,
		"npm ci --ignore-scripts --no-audit",
		"npm --prefix e2e ci --ignore-scripts",
		"npm run ci",
		"pnpm ci",
		"npm cite",
	} {
		if got := unsafeNpmCI(text, nil); len(got) != 0 {
			t.Errorf("%q를 거부함: %q", text, got)
		}
	}
	for _, text := range []string{
		"npm ci",
		"npm  ci",
		"npm ci\n--ignore-scripts",
		"`npm ci`",
		`"npm ci"`,
		"npm ci가 설치함",
		"npm \\\n  ci",
		"npm --prefix e2e ci",
		"npm --silent ci",
		"npm clean-install",
		"npm ic",
		"npm install-clean",
		"npm isntall-clean",
		"npm ci # --ignore-scripts",
		"npm ci && npm run build --ignore-scripts",
		"npm ci --ignore-scripts=false",
		"npm ci --ignore-scripts false",
		"npm ci --ignore-scripts-all",
		"npm ci --ignore-scripts --no-ignore-scripts",
		"npm ci --ignore-scripts --ignore-scripts=false",
	} {
		if got := unsafeNpmCI(text, nil); len(got) == 0 {
			t.Errorf("%q를 놓침", text)
		}
	}

	if got := unsafeNpmCI("a\nnpm ci --ignore-scripts\nnpm ci # b\n", nil); !slices.Equal(got, []string{"3: npm ci # b"}) {
		t.Errorf("찾은 줄 %q", got)
	}
}

// 문서는 ci가 아닌 설치 명령도 거부하고 코드는 npm ci만 거부한다.
func TestUnsafeInstallByFile(t *testing.T) {
	for _, verb := range []string{
		"install", "i", "add", "in", "ins", "inst", "insta", "instal", "isnt", "isnta", "isntal", "isntall",
		"install-test", "it", "install-ci-test", "cit", "clean-install-test", "sit",
		"update", "up", "upgrade", "udpate", "dedupe", "ddp", "link", "ln", "rebuild", "rb", "audit fix",
		"ci", "ic", "clean-install", "install-clean", "isntall-clean",
	} {
		for _, name := range []string{"a.md", "docs/a.MD"} {
			text := "(cd e2e && npm " + verb + ")"
			if got := unsafeInFile(name, text); len(got) != 1 {
				t.Errorf("%s: %q에서 찾은 것 %q", name, text, got)
			}
			text = "(cd e2e && npm " + verb + " --ignore-scripts)"
			if got := unsafeInFile(name, text); len(got) != 0 {
				t.Errorf("%s: %q를 거부함: %q", name, text, got)
			}
		}
	}
	for _, text := range []string{
		"npm --prefix e2e install",
		"npm \\\n  install",
		"npm install --package-lock-only",
		"npm install @playwright/test --ignore-scripts",
		"npm install --ignore-scripts=false",
	} {
		if got := unsafeInFile("a.md", text); len(got) == 0 {
			t.Errorf("%q를 놓침", text)
		}
	}
	for _, text := range []string{"npm init", "npm run install", "npm 설정 파일", "npm items", "pnpm install"} {
		if got := unsafeInFile("a.md", text); len(got) != 0 {
			t.Errorf("%q를 거부함: %q", text, got)
		}
	}
	if got := unsafeInFile("a_test.go", "npm install"); len(got) != 0 {
		t.Errorf("코드의 npm install을 거부함: %q", got)
	}
	if got := unsafeInFile("a.go", "npm ci"); len(got) != 1 {
		t.Errorf("코드의 npm ci를 놓침: %q", got)
	}
}

// 예외는 적은 문구만 뺀다. 같은 파일의 다른 명령은 그대로 걸린다.
func TestUnsafeNpmCIExempt(t *testing.T) {
	exempt := []string{"`npm ci` 뒤에는 통과"}
	for _, c := range []struct {
		text string
		want int
	}{
		{"`npm ci` 뒤에는 통과", 0},
		{"`npm ci` 뒤에는 통과\nnpm ci\n", 1},
		{"`npm ci` 뒤에는 통과, `npm ci` 뒤에는 통과", 1},
		{"예외 문구가 없어짐", 1},
	} {
		if got := unsafeNpmCI(c.text, exempt); len(got) != c.want {
			t.Errorf("%q: %d건이어야 함, 찾은 것 %q", c.text, c.want, got)
		}
	}
}
