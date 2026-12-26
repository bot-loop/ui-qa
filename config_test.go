package uiqa

// e2e/ 설정과 워크플로의 문구를 읽어 안전장치가 남아 있는지 확인한다.
// 값을 계산식으로 바꾸면 찾지 못하고 실패한다.

import (
	"encoding/json"
	"errors"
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

// e2eJob은 ci.yml에서 e2e job의 원문을 돌려준다. 있어야 하는 단계를 찾을 때만 쓴다.
// 없어야 하는 것은 원문에서 찾지 않는다. YAML은 같은 뜻을 다른 글자로 적을 수 있다.
func e2eJob(t *testing.T) string {
	t.Helper()
	_, job := splitE2EJob(t, readText(t, ciPath))
	return job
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

// 원문을 찾는 검사는 두 칸 들여쓴 주석 뒤도 e2e job으로 읽는다.
func TestSplitE2EJob(t *testing.T) {
	top, job := splitE2EJob(t, "on: push\njobs:\n  check:\n    if: a\n  e2e:\n    if: b\n  # 메모\n    env: c\n  next:\n    if: d\n")
	if want := "on: push"; top != want {
		t.Errorf("jobs 앞부분 %q, 기대 %q", top, want)
	}
	if want := "    if: b\n  # 메모\n    env: c\n"; job != want {
		t.Errorf("e2e job %q, 기대 %q", job, want)
	}
}

// loadWorkflow는 워크플로를 YAML로 해석해 최상위 매핑을 돌려준다.
// 파서마다 다르게 읽거나 값을 다른 자리에서 가져오는 표기는 해석하지 않고 거부한다.
// 이름의 대소문자만 다른 것도 겹친 키다. Actions는 with의 이름을 대문자로 바꿔 액션에 넘긴다.
func loadWorkflow(text string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Load([]byte(text), &doc); err != nil {
		return nil, err
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("최상위가 매핑이 아님")
	}
	for _, n := range descendants(root) {
		switch {
		// 별칭은 앞에 앵커가 있어야 하므로 앵커를 거부하면 별칭도 남지 않는다.
		case n.Anchor != "":
			return nil, fmt.Errorf("%d행: 앵커 &%s", n.Line, n.Anchor)
		case n.Style&yaml.TaggedStyle != 0:
			return nil, fmt.Errorf("%d행: 태그 %s", n.Line, n.Tag)
		case n.Kind != yaml.MappingNode:
			continue
		}
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i]
			name := strings.ToLower(key.Value)
			switch {
			case key.Kind != yaml.ScalarNode:
				return nil, fmt.Errorf("%d행: 글자가 아닌 키", key.Line)
			case name == "<<":
				return nil, fmt.Errorf("%d행: 병합 키", key.Line)
			case seen[name]:
				return nil, fmt.Errorf("%d행: 겹친 키 %s", key.Line, key.Value)
			}
			seen[name] = true
		}
	}
	return root, nil
}

// descendants는 n과 그 아래의 모든 노드를 돌려준다. 별칭은 따라가지 않는다.
func descendants(n *yaml.Node) []*yaml.Node {
	nodes := []*yaml.Node{n}
	for _, child := range n.Content {
		nodes = append(nodes, descendants(child)...)
	}
	return nodes
}

// field는 매핑에서 이름이 key인 값을 찾는다. 매핑이 아니거나 키가 없으면 nil이다. 이름의 대소문자는 가리지 않는다.
func field(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if strings.EqualFold(n.Content[i].Value, key) {
			return n.Content[i+1]
		}
	}
	return nil
}

// isScalar는 n이 값이 want인 스칼라인지 돌려준다.
func isScalar(n *yaml.Node, want string) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Value == want
}

// actionSteps는 job에서 저장소가 repo인 액션을 쓰는 단계를 돌려준다. 하위 경로의 액션도 포함한다.
func actionSteps(job *yaml.Node, repo string) []*yaml.Node {
	steps := field(job, "steps")
	if steps == nil {
		return nil
	}
	var found []*yaml.Node
	for _, step := range steps.Content {
		uses := field(step, "uses")
		if uses == nil {
			continue
		}
		name, _, _ := strings.Cut(strings.ToLower(uses.Value), "@")
		if name == repo || strings.HasPrefix(name, repo+"/") {
			found = append(found, step)
		}
	}
	return found
}

// permissionProblems는 최상위 contents: read 말고 다른 권한을 정한 자리를 돌려준다.
func permissionProblems(root *yaml.Node) []string {
	var problems []string
	top := field(root, "permissions")
	if top == nil || len(top.Content) != 2 || !isScalar(field(top, "contents"), "read") {
		problems = append(problems, "최상위 권한은 contents: read 하나여야 함")
	}
	jobs := field(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return append(problems, "jobs가 매핑이 아님")
	}
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		if field(jobs.Content[i+1], "permissions") != nil {
			problems = append(problems, jobs.Content[i].Value+" job이 권한을 따로 정함")
		}
	}
	return problems
}

func e2eNode(root *yaml.Node) *yaml.Node { return field(field(root, "jobs"), "e2e") }

// checkoutProblems는 e2e job에서 토큰을 남기는 checkout을 돌려준다.
func checkoutProblems(root *yaml.Node) []string {
	checkouts := actionSteps(e2eNode(root), "actions/checkout")
	if len(checkouts) == 0 {
		return []string{"e2e job에 checkout이 없음"}
	}
	var problems []string
	for _, step := range checkouts {
		if !isScalar(field(field(step, "with"), "persist-credentials"), "false") {
			problems = append(problems, "checkout이 토큰을 남김")
		}
	}
	return problems
}

// workflowCase는 ci.yml의 old를 new로 한 번 바꾼 워크플로와 그때 나와야 하는 문제다.
type workflowCase struct{ name, old, new, want string }

// testWorkflowProblems는 ci.yml에 문제가 없고, 바꾼 워크플로마다 want 하나만 나오는지 확인한다.
func testWorkflowProblems(t *testing.T, check func(*yaml.Node) []string, cases []workflowCase) {
	t.Helper()
	ci := readText(t, ciPath)
	problems := func(t *testing.T, text string) []string {
		t.Helper()
		root, err := loadWorkflow(text)
		if err != nil {
			t.Fatal(err)
		}
		return check(root)
	}
	for _, p := range problems(t, ci) {
		t.Errorf("%s: %s", ciPath, p)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := problems(t, replaceOnce(t, ci, tc.old, tc.new)); len(got) != 1 || got[0] != tc.want {
				t.Errorf("문제 %q, 기대 %q", got, tc.want)
			}
		})
	}
}

func replaceOnce(t *testing.T, text, old, new string) string {
	t.Helper()
	if n := strings.Count(text, old); n != 1 {
		t.Fatalf("ci.yml에 %q가 %d개", old, n)
	}
	return strings.Replace(text, old, new, 1)
}

// 사례를 넣는 자리다.
const (
	topPermissions = "\npermissions:\n  contents: read\n"
	e2eStart       = "\n  e2e:\n"
	checkStart     = "\n  check:\n"
	persistLine    = "          persist-credentials: false\n"
	installStep    = "      - run: npm ci --ignore-scripts\n"
	retentionEnv   = "      EVIDENCE_RETENTION_DAYS: 14\n"
	spansRetention = "          path: out/spans.jsonl\n          if-no-files-found: error\n          retention-days: ${{ env.EVIDENCE_RETENTION_DAYS }}\n"
	spansWith      = "          path: out/spans.jsonl\n          if-no-files-found: error\n"
)

func TestLoadWorkflowRejects(t *testing.T) {
	ci := readText(t, ciPath)
	for _, tc := range []workflowCase{
		{"앵커", topPermissions, "\npermissions: &p\n  contents: read\n", "앵커 &p"},
		{"값의 앵커", topPermissions, "\npermissions:\n  contents: &p read\n", "앵커 &p"},
		{"별칭", e2eStart, e2eStart + "    permissions: *p\n", "unknown anchor"},
		{"앵커와 별칭", "\n    env:\n      UIQA_RUN_ID:", "\n    permissions: &p {contents: write}\n    outputs: *p\n    env:\n      UIQA_RUN_ID:", "앵커 &p"},
		{"병합 키", e2eStart, e2eStart + "    <<: {permissions: {contents: write}}\n", "병합 키"},
		{"이스케이프한 병합 키", e2eStart, e2eStart + "    \"\\x3c<\": {permissions: {contents: write}}\n", "병합 키"},
		{"겹친 키", persistLine, persistLine + "          \"persist-credential\\x73\": true\n", "겹친 키 persist-credentials"},
		{"대소문자가 다른 겹친 키", persistLine, persistLine + "          Persist-Credentials: true\n", "겹친 키 Persist-Credentials"},
		{"태그", topPermissions, "\npermissions:\n  contents: !!str read\n", "태그 !!str"},
		{"키의 태그", e2eStart, e2eStart + "    !!binary cGVybWlzc2lvbnM=: {contents: write}\n", "태그 !!binary"},
		{"글자가 아닌 키", e2eStart, e2eStart + "    ? [permissions]\n    : write\n", "글자가 아닌 키"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadWorkflow(replaceOnce(t, ci, tc.old, tc.new))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("오류 %v, 기대 %q", err, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, text string }{
		{"둘째 문서", ci + "---\njobs: {}\n"},
		{"빈 파일", ""},
		{"매핑이 아닌 문서", "- jobs\n"},
		{"깨진 YAML", "jobs: {\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadWorkflow(tc.text); err == nil {
				t.Error("오류 없이 읽음")
			}
		})
	}
}

func TestWorkflowPermissions(t *testing.T) {
	const (
		top = "최상위 권한은 contents: read 하나여야 함"
		job = "e2e job이 권한을 따로 정함"
	)
	testWorkflowProblems(t, permissionProblems, []workflowCase{
		{"job", e2eStart, e2eStart + "    permissions:\n      contents: write\n", job},
		{"job의 이스케이프", e2eStart, e2eStart + "    \"\\x70ermissions\": {contents: write}\n", job},
		{"job의 따옴표 키", e2eStart, e2eStart + "    'permissions': {contents: write}\n", job},
		{"job의 쓰기 전체", e2eStart, e2eStart + "    permissions: write-all\n", job},
		{"job의 흐름 표기", "\njobs:\n", "\njobs:\n  x: {runs-on: a, permissions: {contents: write}}\n", "x job이 권한을 따로 정함"},
		{"check job", checkStart, checkStart + "    permissions: write-all\n", "check job이 권한을 따로 정함"},
		{"매핑이 아닌 jobs", "\njobs:\n", "\njobs: []\nx:\n", "jobs가 매핑이 아님"},
		{"최상위 없음", topPermissions, "\n", top},
		{"최상위 쓰기 전체", topPermissions, "\npermissions: write-all\n", top},
		{"최상위 쓰기", topPermissions, "\npermissions: {contents: write}\n", top},
		{"최상위의 다른 권한", topPermissions, topPermissions + "  \"id-toke\\x6e\": write\n", top},
		{"최상위의 다른 이름", topPermissions, "\npermissions: {actions: read}\n", top},
	})
}

func TestE2EJobCheckoutDropsToken(t *testing.T) {
	const (
		kept     = "checkout이 토큰을 남김"
		checkout = "uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1"
	)
	testWorkflowProblems(t, checkoutProblems, []workflowCase{
		{"이스케이프와 주석", persistLine, "          \"persist-credential\\x73\": true\n          # persist-credentials: false\n", kept},
		{"없음", persistLine, "", kept},
		{"주석", persistLine, "          # persist-credentials: false\n", kept},
		{"따옴표 키", persistLine, "          'persist-credentials': true\n", kept},
		{"다른 입력의 여러 줄 값", persistLine, "          path: |\n            persist-credentials: false\n", kept},
		{"둘째 checkout", installStep, "      - " + checkout + "\n" + installStep, kept},
		{"흐름 표기", installStep, "      - {" + checkout + ", with: {persist-credentials: true}}\n" + installStep, kept},
		{"이스케이프한 uses", installStep, "      - \"\\x75ses\": actions/checkout@main\n" + installStep, kept},
		{"대문자 이름", installStep, "      - uses: Actions/Checkout@main\n" + installStep, kept},
		{"하위 경로", installStep, "      - uses: actions/checkout/.@main\n" + installStep, kept},
		{"checkout 없음", e2eStart, "\n  e2e: {}\n  other:\n", "e2e job에 checkout이 없음"},
	})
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
	found, err := bannedInE2E(readText(t, ciPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range found {
		t.Errorf("e2e job에 %q가 있음", banned)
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

// 이름을 점으로 시작하지 않는다. ./로 시작하면 저장소 안의 액션이고 @ 뒤도 폴더 이름이다.
var pinnedAction = regexp.MustCompile(`^\w[\w.-]*(/[\w.-]+)+@[0-9a-f]{40}$`)

// unpinnedActions는 40자 커밋 SHA와 버전 주석이 없는 uses의 값을 돌려준다. 값은 YAML을 해석해 찾는다.
// 버전 주석은 해석하면 사라져 값이 있는 줄의 원문에서 확인한다. 따옴표나 흐름 표기로 적은 줄도 거부한다.
func unpinnedActions(workflow string) ([]string, error) {
	root, err := loadWorkflow(workflow)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(workflow, "\n")
	var found []string
	for _, n := range descendants(root) {
		uses := field(n, "uses")
		if uses == nil {
			continue
		}
		commented := regexp.MustCompile(`^ *(- )?uses: ` + regexp.QuoteMeta(uses.Value) + ` # v\d+\.\d+\.\d+$`)
		if !pinnedAction.MatchString(uses.Value) || uses.Line > len(lines) || !commented.MatchString(lines[uses.Line-1]) {
			found = append(found, fmt.Sprintf("%d행 %s", uses.Line, uses.Value))
		}
	}
	return found, nil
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
		found, err := unpinnedActions(readText(t, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for _, action := range found {
			t.Errorf("%s: SHA로 고정하지 않은 액션: %s", name, action)
		}
	}
}

func TestUnpinnedActions(t *testing.T) {
	const sha = "3d3c42e5aac5ba805825da76410c181273ba90b1"
	for _, line := range []string{
		"      - uses: actions/checkout@" + sha + " # v7.0.1",
		"        uses: github/codeql-action/init@" + sha + " # v4.0.0",
	} {
		if got, err := unpinnedActions("steps:\n" + line + "\n"); err != nil || len(got) != 0 {
			t.Errorf("고정한 액션을 거부함: %q, %v", got, err)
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
		`      - "\x75ses": evil/action@main`,
		`      - "\x75ses": evil/action@` + sha + " # v1.0.0",
		`      - 'uses': actions/checkout@v4`,
		"      - uses:\n          evil/action@main",
		"      - {name: a, uses: actions/checkout@" + sha + "} # v7.0.1",
		`      - uses: "evil/action@m\x61in" # v1.0.0`,
		// YAML은 CR도 줄바꿈으로 세므로 값의 줄 번호가 LF로 나눈 줄 수보다 클 수 있다.
		"      - name: a\r        uses: evil/action@" + sha + " # v1.0.0\r\r        with: {a: b}",
		"      - name: a\r\r\r        uses: evil/action@" + sha,
		"      - uses: ./evil/action@" + sha + " # v1.0.0",
		"      - uses: evil/action@main\n        with:\n          a: |\n            uses: actions/checkout@" + sha + " # v7.0.1",
	} {
		if got, err := unpinnedActions("steps:\n" + line + "\n"); err != nil || len(got) != 1 {
			t.Errorf("고정하지 않은 액션 하나를 찾지 못함: %s\n찾은 것 %q, %v", line, got, err)
		}
	}
}

const retentionName = "EVIDENCE_RETENTION_DAYS"

// retentionProblems는 e2e job의 artifact 보관 기간이 정한 범위를 벗어날 수 있는 자리를 돌려준다.
func retentionProblems(root *yaml.Node) []string {
	job := e2eNode(root)
	uploads := actionSteps(job, "actions/upload-artifact")
	if len(uploads) == 0 {
		return []string{"e2e job에 artifact 업로드가 없음"}
	}
	var problems []string
	days := field(field(job, "env"), retentionName)
	if days == nil {
		return []string{retentionName + "가 e2e job의 env에 없음"}
	}
	if n, err := strconv.Atoi(days.Value); err != nil || n < 1 || n > 30 {
		problems = append(problems, fmt.Sprintf("보관 기간 %q는 1~30일이 아님", days.Value))
	}
	for _, step := range uploads {
		if !isScalar(field(field(step, "with"), "retention-days"), "${{ env."+retentionName+" }}") {
			problems = append(problems, "보관 기간을 정하지 않은 artifact")
		}
	}
	// 단계의 env나 $GITHUB_ENV로 값을 바꾸면 업로드의 표현식이 바뀐 값을 읽는다.
	mentions := 0
	for _, n := range descendants(job) {
		if strings.Contains(strings.ToUpper(n.Value), retentionName) {
			mentions++
		}
	}
	if len(problems) == 0 && mentions != 1+len(uploads) {
		problems = append(problems, retentionName+"를 다른 자리에서도 씀")
	}
	return problems
}

// 증거에는 화면과 요청 원문이 들어가므로 모든 artifact에 30일 이하의 보관 기간을 둔다.
func TestEvidenceRetention(t *testing.T) {
	const (
		unlimited = "보관 기간을 정하지 않은 artifact"
		again     = "EVIDENCE_RETENTION_DAYS를 다른 자리에서도 씀"
	)
	testWorkflowProblems(t, retentionProblems, []workflowCase{
		{"30일 초과", retentionEnv, "      EVIDENCE_RETENTION_DAYS: 31\n", `보관 기간 "31"는 1~30일이 아님`},
		{"0일", retentionEnv, "      EVIDENCE_RETENTION_DAYS: 0\n", `보관 기간 "0"는 1~30일이 아님`},
		{"계산식", retentionEnv, "      EVIDENCE_RETENTION_DAYS: ${{ vars.X }}\n", `보관 기간 "${{ vars.X }}"는 1~30일이 아님`},
		{"이스케이프한 이름", retentionEnv, "      # EVIDENCE_RETENTION_DAYS: 14\n      \"EVIDENCE_RETENTION_DAY\\x53\": 90\n", `보관 기간 "90"는 1~30일이 아님`},
		{"env에 없음", retentionEnv, "", "EVIDENCE_RETENTION_DAYS가 e2e job의 env에 없음"},
		{"보관 기간 없음", spansRetention, spansWith, unlimited},
		{"이스케이프한 retention-days", spansRetention, spansWith + "          \"retention-day\\x73\": 90\n", unlimited},
		{"이스케이프한 업로드", installStep, "      - {\"\\x75ses\": actions/upload-artifact@main, with: {path: a}}\n" + installStep, unlimited},
		{"단계의 env", spansRetention, spansRetention + "        env:\n          \"EVIDENCE_RETENTION_DAY\\x53\": 90\n", again},
		{"GITHUB_ENV", installStep, "      - run: echo EVIDENCE_RETENTION_DAYS=90 >> \"$GITHUB_ENV\"\n" + installStep, again},
		{"업로드 없음", e2eStart, "\n  e2e: {}\n  other:\n", "e2e job에 artifact 업로드가 없음"},
	})
}

// packageManagerWord는 패키지를 설치할 수 있는 명령의 이름이다.
var packageManagerWord = regexp.MustCompile(`(?i)\b(npm|yarn|yarnpkg|pnpm|pnpx|bun|bunx|corepack)\b`)

// installProblems는 e2e job에서 정해진 설치 명령 하나 말고 패키지 관리자를 쓰는 자리를 돌려준다.
func installProblems(root *yaml.Node) []string {
	const want = "npm ci --ignore-scripts"
	job := e2eNode(root)
	installs := 0
	if steps := field(job, "steps"); steps != nil {
		for _, step := range steps.Content {
			if isScalar(field(step, "run"), want) {
				installs++
			}
		}
	}
	mentions := 0
	for _, n := range descendants(job) {
		if packageManagerWord.MatchString(n.Value) {
			mentions++
		}
	}
	if installs != 1 || mentions != 1 {
		return []string{fmt.Sprintf("설치 단계 %d개, 패키지 관리자가 나오는 값 %d개", installs, mentions)}
	}
	return nil
}

// 설치 스크립트와 binding.gyp의 명령은 설치된 @playwright/test를 덮어쓸 수 있다.
func TestE2EJobIgnoresInstallScripts(t *testing.T) {
	const second = "설치 단계 1개, 패키지 관리자가 나오는 값 2개"
	testWorkflowProblems(t, installProblems, []workflowCase{
		{"옵션 없음", installStep, "      - run: npm install\n", "설치 단계 0개, 패키지 관리자가 나오는 값 1개"},
		{"설치 없음", installStep, "", "설치 단계 0개, 패키지 관리자가 나오는 값 0개"},
		{"주석", installStep, "      # npm ci --ignore-scripts\n      - run: \"np\\x6d install\"\n", "설치 단계 0개, 패키지 관리자가 나오는 값 1개"},
		{"이스케이프한 둘째 설치", installStep, installStep + "      - run: \"\\x6epm install\"\n", "설치 단계 1개, 패키지 관리자가 나오는 값 2개"},
		{"줄을 나눈 둘째 설치", installStep, installStep + "      - run: \"n\\\n          pm install\"\n", "설치 단계 1개, 패키지 관리자가 나오는 값 2개"},
		{"run이 아닌 자리", installStep, "      - name: npm ci --ignore-scripts\n        run: a\n", "설치 단계 0개, 패키지 관리자가 나오는 값 1개"},
		{"yarn", installStep, installStep + "      - run: yarn install\n", second},
		{"yarnpkg", installStep, installStep + "      - run: yarnpkg\n", second},
		{"pnpm", installStep, installStep + "      - run: pnpm install\n", second},
		{"pnpx", installStep, installStep + "      - run: pnpx a\n", second},
		{"bun", installStep, installStep + "      - run: bun install\n", second},
		{"bunx", installStep, installStep + "      - run: bunx a\n", second},
		{"corepack", installStep, installStep + "      - run: corepack enable\n", second},
		{"이스케이프한 다른 관리자", installStep, installStep + "      - run: \"\\x79arn\"\n", second},
		{"대문자", installStep, installStep + "      - run: Yarn\n", second},
		{"설치 액션", installStep, installStep + "      - uses: pnpm/action-setup@v4\n", second},
		{"설치를 바꿈", installStep, "      - run: pnpm install\n", "설치 단계 0개, 패키지 관리자가 나오는 값 1개"},
	})
}

// 직접 실행하면 승인되지 않은 TC의 테스트도 돈다.
func directRunProblems(root *yaml.Node) []string {
	var problems []string
	for _, n := range descendants(e2eNode(root)) {
		if found := regexp.MustCompile(`playwright\s+test`).FindString(n.Value); found != "" {
			problems = append(problems, fmt.Sprintf("선택을 거치지 않고 %q를 실행함", found))
		}
	}
	return problems
}

func TestE2EJobRunsSelectedOnly(t *testing.T) {
	job := e2eJob(t)
	lint := strings.Index(job, "\n        run: go run ./cmd/uiqa tc lint\n")
	run := strings.Index(job, "\n        run: go run ./cmd/uiqa run --run \"$UIQA_RUN_ID\" --seed-when-empty\n")
	if lint < 0 || run < lint {
		t.Error("e2e job은 uiqa tc lint 뒤에 uiqa run으로 테스트를 실행함")
	}
	const problem = `선택을 거치지 않고 "playwright test"를 실행함`
	testWorkflowProblems(t, directRunProblems, []workflowCase{
		{"직접 실행", installStep, installStep + "      - run: npx playwright test\n", problem},
		{"이스케이프", installStep, installStep + "      - run: \"npx playwright\\x20test\"\n", problem},
	})
}

// 실패한 TC를 한 번 더 돌리고 원인 후보를 남긴 뒤 artifact를 올린다. 다시 실행한 결과의 span도 남긴다.
func TestE2EJobClassifiesFailures(t *testing.T) {
	job := e2eJob(t)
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
	job := e2eJob(t)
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
