package uiqa

// e2e/ 설정과 워크플로의 문구를 읽어 안전장치가 남아 있는지 확인한다.
// 값을 계산식으로 바꾸면 찾지 못하고 실패한다.

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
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

// e2eJob은 ci.yml에서 jobs 앞부분(모든 job에 적용)과 e2e job을 돌려준다.
func e2eJob(t *testing.T) (top, job string) {
	t.Helper()
	top, jobs, ok := strings.Cut(readText(t, ".github/workflows/ci.yml"), "\njobs:\n")
	if !ok {
		t.Fatal("jobs가 없음")
	}
	_, job, ok = strings.Cut("\n"+jobs, "\n  e2e:\n")
	if !ok {
		t.Fatal("e2e job이 없음")
	}
	if next := regexp.MustCompile(`(?m)^  \S`).FindStringIndex(job); next != nil {
		job = job[:next[0]]
	}
	return top, job
}

func TestE2EJobHasNoSecrets(t *testing.T) {
	top, job := e2eJob(t)
	for _, banned := range []string{"secrets.", "secrets:", "github.token"} {
		if strings.Contains(top+job, banned) {
			t.Errorf("e2e job에 %q가 있음", banned)
		}
	}
	if !strings.Contains(top, "\npermissions:\n  contents: read") || strings.Contains(job, "permissions:") {
		t.Error("e2e job의 권한은 최상위 contents: read만 씀")
	}
	if !strings.Contains(job, "persist-credentials: false") {
		t.Error("checkout이 토큰을 남김")
	}
	pinned := regexp.MustCompile(`@[0-9a-f]{40} # v\d+\.\d+\.\d+$`)
	for _, line := range strings.Split(job, "\n") {
		if strings.Contains(line, "uses:") && !pinned.MatchString(line) {
			t.Errorf("SHA로 고정하지 않은 액션: %s", strings.TrimSpace(line))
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
		"go run ./cmd/uiqa record \"${args[@]}\" --output-base \"$ARTIFACT_URL\"\n",
		"if [ -f \"out/$UIQA_RUN_ID-r1/results.json\" ]; then\n            go run ./cmd/uiqa record \"${args[@]}\" --run \"$UIQA_RUN_ID-r1\"\n          fi\n",
	} {
		i := strings.Index(job, want)
		if i <= last {
			t.Errorf("e2e job에 %q가 없거나 순서가 다름", want)
		}
		last = i
	}
	ci := readText(t, ".github/workflows/ci.yml")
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
