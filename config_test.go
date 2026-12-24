package uiqa

// e2e/ 설정과 워크플로의 문구를 읽어 안전장치가 남아 있는지 확인한다.
// 값을 계산식으로 바꾸면 찾지 못하고 실패한다.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/bot-loop/ui-qa/testcase"
)

const configPath = "e2e/playwright.config.ts"

func readText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var tsComment = regexp.MustCompile(`(?s)/\*.*?\*/|(?m:^\s*//[^\n]*$)`)

// readCode는 주석을 뺀 TypeScript 원문을 돌려준다. 주석으로 남긴 설정은 설정이 아니다.
func readCode(t *testing.T, name string) string {
	t.Helper()
	return tsComment.ReplaceAllString(readText(t, name), "")
}

// requireSetting은 key가 설정에 한 번만 나오고 그 줄의 값이 want인지 확인한다.
func requireSetting(t *testing.T, code, key, want string) {
	t.Helper()
	found := regexp.MustCompile(`\b`+key+`\b[^\n]*`).FindAllString(code, -1)
	if len(found) != 1 || found[0] != key+": "+want+"," {
		t.Errorf("%s: %s는 %q 한 줄이어야 함, 찾은 것 %q", configPath, key, want, found)
	}
}

func TestPackageVersionsExact(t *testing.T) {
	var pkg struct {
		Private         bool              `json:"private"`
		Type            string            `json:"type"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal([]byte(readText(t, "e2e/package.json")), &pkg); err != nil {
		t.Fatal(err)
	}
	if !pkg.Private || pkg.Type != "module" {
		t.Errorf("private=%v type=%q", pkg.Private, pkg.Type)
	}
	for _, name := range []string{"@playwright/test", "@types/node", "typescript"} {
		if pkg.DevDependencies[name] == "" {
			t.Errorf("devDependencies에 %s가 없음", name)
		}
	}
	exact := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	for _, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name, version := range deps {
			if !exact.MatchString(version) {
				t.Errorf("%s: 버전 %q는 범위 기호 없는 X.Y.Z여야 함", name, version)
			}
		}
	}
}

func TestConfigTargetsLoopback(t *testing.T) {
	code := readCode(t, configPath)
	for _, want := range []string{
		"const host = '127.0.0.1';",
		"if (!/^[0-9]{1,5}$/.test(port)) {",
		"const baseURL = `http://${host}:${port}`;",
		"--addr ${host}:${port} ",
		"url: `${baseURL}/healthz`,",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("%s에 %q가 없음", configPath, want)
		}
	}
	// 위의 상수 말고 다른 주소를 넣지 않는다. project의 use.baseURL도 포함한다.
	if n := strings.Count(code, "://"); n != 1 {
		t.Errorf("%s: URL은 baseURL 상수 하나여야 함, %d개", configPath, n)
	}
	if strings.Contains(code, "baseURL:") {
		t.Errorf("%s: baseURL을 다시 정함", configPath)
	}
}

func TestConfigServerNotReused(t *testing.T) {
	requireSetting(t, readCode(t, configPath), "reuseExistingServer", "false")
}

func TestConfigNoRetries(t *testing.T) {
	code := readCode(t, configPath)
	requireSetting(t, code, "retries", "0")
	requireSetting(t, code, "failOnFlakyTests", "true")
}

func TestConfigForbidsOnly(t *testing.T) {
	requireSetting(t, readCode(t, configPath), "forbidOnly", "true")
}

func TestSpecsImportFixtures(t *testing.T) {
	const root = "e2e/tests"
	playwright := regexp.MustCompile(`['"](@playwright/|playwright)[^'"]*['"]`)
	specs := 0
	err := fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || name == "fixtures.ts" {
			return err
		}
		code := readCode(t, path.Join(root, name))
		if m := playwright.FindString(code); m != "" {
			t.Errorf("%s/%s: %s를 직접 가져옴. test와 expect는 fixtures에서 가져옴", root, name, m)
		}
		if !strings.HasSuffix(name, ".spec.ts") {
			return nil
		}
		specs++
		from := "./fixtures"
		if depth := strings.Count(name, "/"); depth > 0 {
			from = strings.Repeat("../", depth) + "fixtures"
		}
		imports := regexp.MustCompile(`(?m)^import \{[^}]*\btest\b[^}]*\} from '` + regexp.QuoteMeta(from) + `';`)
		if !imports.MatchString(code) {
			t.Errorf("%s/%s: %q에서 test를 가져오지 않음", root, name, from)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if specs == 0 {
		t.Error("spec 파일이 없음")
	}
}

// casesWithoutTest는 아직 테스트가 없어도 되는 승인 전 에이전트용 TC의 id다. 테스트를 만들거나 승인하면 뺀다.
var casesWithoutTest []string

// casePairProblems는 테스트가 없는 에이전트용 TC와 더는 맞지 않는 예외를 돌려준다. linked는 테스트의 tc 주석 값이다.
func casePairProblems(cases []testcase.Case, linked map[string]bool, exempt []string) []string {
	var problems []string
	waiting := map[string]bool{}
	for _, c := range cases {
		if c.Audience != testcase.Agent || linked[c.ID] {
			continue
		}
		if c.Status == testcase.Draft && slices.Contains(exempt, c.ID) {
			waiting[c.ID] = true
			continue
		}
		problems = append(problems, fmt.Sprintf("에이전트용 TC %q(%s)에 테스트가 없음", c.ID, c.Status))
	}
	for _, id := range exempt {
		if !waiting[id] {
			problems = append(problems, fmt.Sprintf("casesWithoutTest의 %q는 테스트가 없는 승인 전 에이전트용 TC가 아님", id))
		}
	}
	return problems
}

func TestCasePairProblems(t *testing.T) {
	const (
		missing = `에이전트용 TC "a"(%s)에 테스트가 없음`
		stale   = `casesWithoutTest의 "a"는 테스트가 없는 승인 전 에이전트용 TC가 아님`
	)
	agent := func(s testcase.Status) testcase.Case {
		return testcase.Case{ID: "a", Audience: testcase.Agent, Status: s}
	}
	// 짝이 있는 TC가 아무리 많아도 짝 없는 TC를 가리지 않는다.
	paired := []testcase.Case{
		{ID: "p1", Audience: testcase.Agent, Status: testcase.Draft},
		{ID: "p2", Audience: testcase.Agent, Status: testcase.Approved},
	}
	for _, tc := range []struct {
		name   string
		cases  []testcase.Case
		linked bool
		exempt []string
		want   []string
	}{
		{name: "짝 있음", cases: []testcase.Case{agent(testcase.Draft)}, linked: true},
		{name: "짝 없는 초안", cases: []testcase.Case{agent(testcase.Draft)}, want: []string{fmt.Sprintf(missing, "draft")}},
		{name: "짝 없는 승인", cases: []testcase.Case{agent(testcase.Approved)}, want: []string{fmt.Sprintf(missing, "approved")}},
		{name: "사람용", cases: []testcase.Case{{ID: "a", Audience: testcase.Human, Status: testcase.Draft}}},
		{name: "예외 초안", cases: []testcase.Case{agent(testcase.Draft)}, exempt: []string{"a"}},
		{name: "예외 승인", cases: []testcase.Case{agent(testcase.Approved)}, exempt: []string{"a"},
			want: []string{fmt.Sprintf(missing, "approved"), stale}},
		{name: "테스트가 생긴 예외", cases: []testcase.Case{agent(testcase.Draft)}, linked: true, exempt: []string{"a"}, want: []string{stale}},
		{name: "없는 TC의 예외", exempt: []string{"a"}, want: []string{stale}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			linked := map[string]bool{"p1": true, "p2": true, "a": tc.linked}
			if got := casePairProblems(slices.Concat(paired, tc.cases), linked, tc.exempt); !slices.Equal(got, tc.want) {
				t.Errorf("문제 = %q, 기대 %q", got, tc.want)
			}
		})
	}
}

// 승인할 TC에 테스트가 없으면 승인한 뒤 uiqa run이 종료 코드 2로 끝난다. 승인 전에 짝을 확인한다.
func TestSpecsLinkCases(t *testing.T) {
	// 첫 승인(#14)에 필요한 에이전트용 TC 수다.
	const wantReady = 5
	cases, problems, err := testcase.Load("tc")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Errorf("tc/%s: %s: %s", p.File, p.Code, p.Detail)
	}
	byID := map[string]testcase.Case{}
	for _, c := range cases {
		byID[c.ID] = c
	}

	testCall := regexp.MustCompile(`(?m)^\s*test\(`)
	annotation := regexp.MustCompile(`type: 'tc', description: '([^']*)'`)
	seen := map[string]bool{}
	ready := 0
	err = fs.WalkDir(os.DirFS("e2e/tests"), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".spec.ts") {
			return err
		}
		code := readCode(t, path.Join("e2e/tests", name))
		found := annotation.FindAllStringSubmatch(code, -1)
		if calls := testCall.FindAllString(code, -1); len(calls) != len(found) {
			t.Errorf("%s: 테스트 %d개에 읽을 수 있는 tc 주석 %d개", name, len(calls), len(found))
		}
		for _, m := range found {
			id := m[1]
			if seen[id] {
				t.Errorf("%s: tc 주석 %q가 두 번 나옴", name, id)
			}
			seen[id] = true
			if id == testcase.SeedID {
				continue
			}
			c, ok := byID[id]
			if !ok || c.Audience != testcase.Agent {
				t.Errorf("%s: tc 주석 %q에 맞는 에이전트용 TC가 tc/에 없음", name, id)
				continue
			}
			if len(c.Gaps) == 0 && len(c.Steps) > 0 {
				ready++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range casePairProblems(cases, seen, casesWithoutTest) {
		t.Error(p)
	}
	if ready < wantReady {
		t.Errorf("테스트가 있고 승인할 수 있는 에이전트용 TC %d개, %d개 이상이어야 함", ready, wantReady)
	}
}

const ciPath = ".github/workflows/ci.yml"

// e2eJob은 ci.yml에서 jobs 앞부분(모든 job에 적용)과 e2e job을 돌려준다.
func e2eJob(t *testing.T) (top, job string) {
	t.Helper()
	return splitE2EJob(t, readText(t, ciPath))
}

func splitE2EJob(t *testing.T, ci string) (top, job string) {
	t.Helper()
	top, jobs, ok := strings.Cut(ci, "\njobs:\n")
	if !ok {
		t.Fatal("jobs가 없음")
	}
	_, job, ok = strings.Cut("\n"+jobs, "\n  e2e:\n")
	if !ok {
		t.Fatal("e2e job이 없음")
	}
	// 두 칸 들여쓴 주석은 다음 job이 아니다.
	if next := regexp.MustCompile(`(?m)^  [^\s#]`).FindStringIndex(job); next != nil {
		job = job[:next[0]]
	}
	return top, job
}

// 글자를 찾는 검사는 두 칸 들여쓴 주석 뒤도 e2e job으로 읽는다.
func TestSplitE2EJob(t *testing.T) {
	top, job := splitE2EJob(t, "on: push\njobs:\n  check:\n    if: a\n  e2e:\n    if: b\n  # 메모\n    env: c\n  next:\n    if: d\n")
	if want := "on: push"; top != want {
		t.Errorf("jobs 앞부분 %q, 기대 %q", top, want)
	}
	if want := "    if: b\n  # 메모\n    env: c\n"; job != want {
		t.Errorf("e2e job %q, 기대 %q", job, want)
	}
}

const (
	bannedToken = "github.token"
	bannedWhole = "속성 이름 없는 github"
)

// githubRead는 github과 바로 뒤의 속성 이름을 찾는다. 이름과 점 사이의 공백은 표현식에서 뜻이 없다.
var githubRead = regexp.MustCompile(`\bgithub\b(?:\s*\.\s*([\w-]+))?`)

// resolved는 별칭이 가리키는 노드를 돌려준다.
func resolved(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// entry는 매핑에서 이름이 key인 값을 찾는다. rest는 나머지 이름과 값이다. key는 정확히 하나여야 한다.
func entry(n *yaml.Node, key string) (value *yaml.Node, rest []*yaml.Node, err error) {
	n = resolved(n)
	if n.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("%s를 찾을 자리가 매핑이 아님", key)
	}
	count := 0
	for i := 0; i+1 < len(n.Content); i += 2 {
		if resolved(n.Content[i]).Value == key {
			value = n.Content[i+1]
			count++
			continue
		}
		rest = append(rest, n.Content[i], n.Content[i+1])
	}
	if count != 1 {
		return nil, nil, fmt.Errorf("%s가 %d개, 하나여야 함", key, count)
	}
	return value, rest, nil
}

// e2eScalars는 e2e job에 적용되는 이름과 값을 YAML로 해석해 돌려준다. jobs 밖의 설정과 e2e job이 대상이다.
// 이스케이프는 풀리고 주석은 빠진다. 별칭은 다른 job에 있는 앵커의 내용까지 따라간다.
func e2eScalars(ci string) ([]string, error) {
	var doc yaml.Node
	if err := yaml.Load([]byte(ci), &doc); err != nil {
		return nil, err
	}
	jobs, nodes, err := entry(doc.Content[0], "jobs")
	if err != nil {
		return nil, err
	}
	job, _, err := entry(jobs, "e2e")
	if err != nil {
		return nil, err
	}
	nodes = append(nodes, job)

	var scalars []string
	seen := map[*yaml.Node]bool{}
	for len(nodes) > 0 {
		n := resolved(nodes[0])
		nodes = nodes[1:]
		// 앵커가 자기 자신을 품을 수 있어 한 번만 본다.
		if seen[n] {
			continue
		}
		seen[n] = true
		if n.Kind == yaml.ScalarNode {
			scalars = append(scalars, n.Value)
		}
		nodes = append(nodes, n.Content...)
	}
	return scalars, nil
}

// bannedInE2E는 e2e job에 두지 않는 문구 가운데 ci에 있는 것을 돌려준다. YAML을 해석한 값에서 찾는다.
// 표현식의 이름은 대소문자를 가리지 않고 secrets['X'], toJSON(secrets)로도 읽을 수 있어 단어 전체를 찾는다.
// github은 token이 아닌 속성을 이름으로 읽을 때만 허용한다.
// github['token'], toJSON(github), github.*는 token을 이름으로 쓰지 않고도 토큰을 읽는다.
func bannedInE2E(ci string) ([]string, error) {
	scalars, err := e2eScalars(ci)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, text := range scalars {
		text = strings.ToLower(text)
		if strings.Contains(text, "secrets") {
			found = append(found, "secrets")
		}
		for _, m := range githubRead.FindAllStringSubmatch(text, -1) {
			switch m[1] {
			case "":
				found = append(found, bannedWhole)
			case "token":
				found = append(found, bannedToken)
			}
		}
	}
	return found, nil
}

func TestE2EJobHasNoSecrets(t *testing.T) {
	top, job := e2eJob(t)
	found, err := bannedInE2E(readText(t, ciPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range found {
		t.Errorf("e2e job에 %q가 있음", banned)
	}
	if !strings.Contains(top, "\npermissions:\n  contents: read") || strings.Contains(job, "permissions:") {
		t.Error("e2e job의 권한은 최상위 contents: read만 씀")
	}
	if !strings.Contains(job, "persist-credentials: false") {
		t.Error("checkout이 토큰을 남김")
	}
}

func TestE2EJobRejectsSecretForms(t *testing.T) {
	ci := readText(t, ciPath)
	const (
		inJob = "\n    env:\n      UIQA_RUN_ID:"
		atTop = "\njobs:\n"
	)
	for _, tc := range []struct{ name, anchor, insert, want string }{
		{"점", inJob, "\n    if: ${{ secrets.X }}", "secrets"},
		{"대괄호", inJob, "\n    if: ${{ secrets['X'] }}", "secrets"},
		{"toJSON", inJob, "\n    if: ${{ toJSON(secrets) }}", "secrets"},
		{"대문자", inJob, "\n    if: ${{ SECRETS['X'] }}", "secrets"},
		{"재사용 워크플로", inJob, "\n    secrets: inherit", "secrets"},
		{"두 칸 주석 뒤", inJob, "\n  # 메모\n    if: ${{ secrets['X'] }}", "secrets"},
		{"최상위 env", atTop, "\nenv:\n  X: ${{ toJSON(secrets) }}", "secrets"},
		{"GITHUB_TOKEN", inJob, "\n    if: ${{ GitHub.Token }}", bannedToken},
		{"github 점 공백", inJob, "\n    if: ${{ github . token }}", bannedToken},
		{"github 대괄호", inJob, "\n    if: ${{ github['token'] }}", bannedWhole},
		{"github 대괄호 공백", inJob, "\n    if: ${{ github [ 'token' ] }}", bannedWhole},
		{"github 대괄호 대문자", inJob, "\n    if: ${{ GitHub['TOKEN'] }}", bannedWhole},
		{"github 대괄호 계산식", inJob, "\n    if: ${{ github[format('to{0}', 'ken')] }}", bannedWhole},
		{"github toJSON", inJob, "\n    if: ${{ toJSON(github) }}", bannedWhole},
		{"github toJSON 공백", inJob, "\n    if: ${{ tojson( github ) }}", bannedWhole},
		{"github 필터", inJob, "\n    if: ${{ join(github.*) }}", bannedWhole},
		{"github 괄호 없는 if", inJob, "\n    if: contains(toJSON(github), 'x')", bannedWhole},
		{"github 이스케이프 x", inJob, "\n    if: \"${{ \\x67ithub['token'] }}\"", bannedWhole},
		{"github 이스케이프 u", inJob, "\n    if: \"${{ toJSON(\\u0067ithub) }}\"", bannedWhole},
		{"github 이스케이프 U", inJob, "\n    if: \"${{ \\U00000067ithub.token }}\"", bannedToken},
		{"token 이스케이프", inJob, "\n    if: \"${{ github.\\x74oken }}\"", bannedToken},
		{"github 줄 잇기", inJob, "\n    if: \"${{ git\\\n      hub['token'] }}\"", bannedWhole},
		{"secrets 이스케이프", inJob, "\n    if: \"${{ \\x73ecrets['X'] }}\"", "secrets"},
		{"이름의 이스케이프", inJob, "\n    \"\\x73ecrets\": inherit", "secrets"},
		{"최상위 이름의 이스케이프", atTop, "\n\"\\x73ecrets\": a", "secrets"},
		{"최상위 env의 이스케이프", atTop, "\nenv:\n  X: \"${{ \\x67ithub['token'] }}\"", bannedWhole},
		{"최상위 env의 github 대괄호", atTop, "\nenv:\n  X: ${{ github['token'] }}", bannedWhole},
		{"최상위 env의 github toJSON", atTop, "\nenv:\n  X: ${{ toJSON(github) }}", bannedWhole},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if n := strings.Count(ci, tc.anchor); n != 1 {
				t.Fatalf("ci.yml에 %q가 %d개", tc.anchor, n)
			}
			got, err := bannedInE2E(strings.Replace(ci, tc.anchor, tc.insert+tc.anchor, 1))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Errorf("찾은 것 %q, 기대 %q", got, tc.want)
			}
		})
	}
}

func TestBannedInE2EReadsYAML(t *testing.T) {
	for _, tc := range []struct {
		name, ci string
		want     []string
	}{
		{"다른 job의 앵커", "jobs:\n  check:\n    env: &x\n      X: ${{ github['token'] }}\n  e2e:\n    env: *x\n", []string{bannedWhole}},
		{"별칭이 가리키는 job", "x: &x\n  if: a\njobs:\n  check: &c\n    if: ${{ github.token }}\n  e2e: *c\n", []string{bannedToken}},
		{"자기를 품은 앵커", "jobs:\n  e2e: &x\n    env: *x\n    if: ${{ github.token }}\n", []string{bannedToken}},
		{"이스케이프한 job 이름", "jobs:\n  \"e2\\x65\":\n    if: ${{ github.token }}\n", []string{bannedToken}},
		{"다른 job", "jobs:\n  check:\n    if: ${{ github.token }}\n  e2e:\n    if: ${{ github.sha }}\n", nil},
		{"주석", "# secrets\njobs:\n  e2e:\n    # github.token\n    if: a\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bannedInE2E(tc.ci)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("찾은 것 %q, 기대 %q", got, tc.want)
			}
		})
	}
}

// 검사할 자리를 정하지 못한 워크플로는 문구가 없다고 하지 않고 오류로 끝낸다.
func TestBannedInE2ERejectsUnreadable(t *testing.T) {
	for _, tc := range []struct{ name, ci string }{
		{"빈 파일", ""},
		{"주석뿐인 파일", "# jobs\n"},
		{"빈 문서", "---\n"},
		{"깨진 YAML", "jobs:\n  e2e: {if: \"a\n"},
		{"매핑이 아닌 문서", "- jobs\n"},
		{"jobs 없음", "on: push\n"},
		{"e2e 없음", "jobs:\n  check:\n    if: a\n"},
		{"매핑이 아닌 jobs", "jobs: e2e\n"},
		{"목록인 jobs", "jobs: [e2e, a]\n"},
		{"e2e 두 개", "jobs:\n  e2e:\n    if: a\n  \"\\x652e\":\n    if: b\n"},
		{"문서 두 개", "jobs:\n  e2e:\n    if: a\n---\njobs:\n  e2e:\n    if: ${{ github.token }}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := bannedInE2E(tc.ci); err == nil {
				t.Errorf("오류 없이 %q를 돌려줌", got)
			}
		})
	}
}

var (
	usesLine   = regexp.MustCompile(`(?m)^.*\buses["']?\s*:.*$`)
	pinnedUses = regexp.MustCompile(`^\s*(- )?uses: [\w.-]+(/[\w.-]+)+@[0-9a-f]{40} # v\d+\.\d+\.\d+$`)
)

// unpinnedActions는 40자 커밋 SHA와 버전 주석이 없는 uses 줄을 돌려준다.
func unpinnedActions(workflow string) []string {
	var found []string
	for _, line := range usesLine.FindAllString(workflow, -1) {
		if !pinnedUses.MatchString(line) {
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

func TestWorkflowActionsPinned(t *testing.T) {
	files, err := filepath.Glob(filepath.FromSlash(".github/workflows/*.y*ml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("워크플로가 없음")
	}
	for _, name := range files {
		for _, line := range unpinnedActions(readText(t, name)) {
			t.Errorf("%s: SHA로 고정하지 않은 액션: %s", name, line)
		}
	}
}

func TestUnpinnedActions(t *testing.T) {
	const sha = "3d3c42e5aac5ba805825da76410c181273ba90b1"
	for _, line := range []string{
		"      - uses: actions/checkout@" + sha + " # v7.0.1",
		"        uses: github/codeql-action/init@" + sha + " # v4.0.0",
	} {
		if got := unpinnedActions("steps:\n" + line + "\n"); len(got) != 0 {
			t.Errorf("고정한 액션을 거부함: %q", got)
		}
	}
	for _, line := range []string{
		"      - uses: actions/checkout@v4",
		"      - uses: actions/checkout@v7.0.1",
		"      - uses: actions/checkout@main # v7.0.1",
		"      - uses: actions/checkout@" + sha[:7] + " # v7.0.1",
		"      - uses: actions/checkout@" + sha,
		"      - uses: actions/checkout@v4 # @" + sha + " # v7.0.1",
		"      - {uses: actions/checkout@v4}",
		`      - "uses": actions/checkout@v4`,
		"      - uses : actions/checkout@v4",
		"      - uses: docker://alpine:3.22",
	} {
		if got := unpinnedActions("steps:\n" + line + "\n"); len(got) != 1 {
			t.Errorf("고정하지 않은 액션을 놓침: %s", line)
		}
	}
}

// 증거에는 화면과 요청 원문이 들어가므로 모든 artifact에 30일 이하의 보관 기간을 둔다.
func TestEvidenceRetention(t *testing.T) {
	_, job := e2eJob(t)
	found := regexp.MustCompile(`(?m)^      EVIDENCE_RETENTION_DAYS: (\d+)$`).FindAllStringSubmatch(job, -1)
	if len(found) != 1 {
		t.Fatalf("EVIDENCE_RETENTION_DAYS는 e2e job의 env에 한 번 정함, %d개", len(found))
	}
	if days, err := strconv.Atoi(found[0][1]); err != nil || days < 1 || days > 30 {
		t.Errorf("보관 기간 %s일은 1~30 밖", found[0][1])
	}
	uploads := strings.Count(job, "uses: actions/upload-artifact@")
	limited := strings.Count(job, "\n          retention-days: ${{ env.EVIDENCE_RETENTION_DAYS }}\n")
	if uploads == 0 || uploads != limited || strings.Count(job, "retention-days:") != limited {
		t.Errorf("artifact 업로드 %d개 가운데 보관 기간을 정한 것 %d개", uploads, limited)
	}
}

var npmInstall = regexp.MustCompile(`(?m)^.*\bnpm\s+(?:ci|i|install)\b.*$`)

// 설치 스크립트와 binding.gyp의 명령은 설치된 @playwright/test를 덮어쓸 수 있다.
func TestE2EJobIgnoresInstallScripts(t *testing.T) {
	_, job := e2eJob(t)
	found := npmInstall.FindAllString(job, -1)
	if len(found) != 1 || found[0] != "      - run: npm ci --ignore-scripts" {
		t.Errorf("e2e job의 설치는 npm ci --ignore-scripts 한 번이어야 함, 찾은 것 %q", found)
	}
}

func TestE2EJobRunsSelectedOnly(t *testing.T) {
	_, job := e2eJob(t)
	lint := strings.Index(job, "\n        run: go run ./cmd/uiqa tc lint\n")
	run := strings.Index(job, "\n        run: go run ./cmd/uiqa run --run \"$UIQA_RUN_ID\" --seed-when-empty\n")
	if lint < 0 || run < lint {
		t.Error("e2e job은 uiqa tc lint 뒤에 uiqa run으로 테스트를 실행함")
	}
	// 직접 실행하면 승인되지 않은 TC의 테스트도 돈다.
	if found := regexp.MustCompile(`playwright\s+test`).FindString(job); found != "" {
		t.Errorf("e2e job이 선택을 거치지 않고 %q를 실행함", found)
	}
}

// 실패한 TC를 한 번 더 돌리고 원인 후보를 남긴 뒤 artifact를 올린다. 다시 실행한 결과의 span도 남긴다.
func TestE2EJobClassifiesFailures(t *testing.T) {
	_, job := e2eJob(t)
	last := -1
	for _, want := range []string{
		"run: go run ./cmd/uiqa judge --run \"$UIQA_RUN_ID\"",
		"if: ${{ !cancelled() }}\n        run: go run ./cmd/uiqa rerun --run \"$UIQA_RUN_ID\"\n",
		"if: ${{ !cancelled() }}\n        run: go run ./cmd/uiqa triage classify --run \"$UIQA_RUN_ID\"\n",
		"id: evidence_upload",
		"go run ./cmd/uiqa record \"${args[@]}\" --output-base \"$ARTIFACT_URL\" || code=$?\n",
		"if [ -f \"out/$UIQA_RUN_ID-r1/results.json\" ]; then\n            go run ./cmd/uiqa record \"${args[@]}\" --run \"$UIQA_RUN_ID-r1\"\n          fi\n          exit \"$code\"\n",
	} {
		i := strings.Index(job, want)
		if i <= last {
			t.Errorf("e2e job에 %q가 없거나 순서가 다름", want)
		}
		last = i
	}
	ci := readText(t, ciPath)
	_, check, _ := strings.Cut(ci, "\n  check:\n")
	check, _, _ = strings.Cut(check, "\n  e2e:\n")
	if !strings.Contains(check+"\n", "\n      - run: go run ./cmd/uiqa triage lint\n") {
		t.Error("check job이 uiqa triage lint를 돌리지 않음")
	}
}

// PR 실행은 증거를 모으기 전에 단언 보호 검사 결과를 실행 폴더에 남긴다. 위반(1)만 넘기고 나머지 코드는 실패다.
func TestE2EJobKeepsGuardResult(t *testing.T) {
	_, job := e2eJob(t)
	const step = `      - name: 단언 보호 검사 결과
        if: ${{ !cancelled() && github.event_name == 'pull_request' }}
        env:
          BASE_SHA: ${{ github.event.pull_request.base.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
        run: |
          go build -o "$RUNNER_TEMP/assertguard" ./cmd/assertguard
          "$RUNNER_TEMP/assertguard" check --base "$BASE_SHA" --head "$HEAD_SHA" --json "out/$UIQA_RUN_ID/assertguard.json" || [ $? -eq 1 ]
      - name: 증거 수집
`
	if !strings.Contains(job, step) {
		t.Error("e2e job의 증거 수집 앞에 단언 보호 검사 결과 단계가 없거나 다름")
	}
}
