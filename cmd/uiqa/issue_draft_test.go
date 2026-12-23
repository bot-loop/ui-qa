package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const draftDir = "out/1234567890-1/_issue/demo-order"

// draftRun은 실패한 TC 하나의 실행 자료를 둔 작업 폴더로 옮기고 fixture 폴더를 돌려준다.
func draftRun(t *testing.T) string {
	t.Helper()
	fixture, err := filepath.Abs("../../issuedraft/testdata/failed")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for name, path := range map[string]string{
		"selection.json":  "out/1234567890-1/selection.json",
		"results.json":    "out/1234567890-1/results.json",
		"triage.json":     "out/1234567890-1/triage.json",
		"manifest.json":   "out/1234567890-1/demo-order/manifest.json",
		"report.json":     "out/1234567890-1/_raw/report.json",
		"demo-order.yaml": "tc/demo-order.yaml",
		"CODEOWNERS":      ".github/CODEOWNERS",
		"situation.txt":   "situation.txt",
	} {
		writeFile(t, path, readFile(t, filepath.Join(fixture, name)))
	}
	return fixture
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func issueDraft(extra ...string) (int, string, string) {
	return exec(append([]string{"issue-draft", "--run", "1234567890-1", "--tc", "demo-order", "--container", "example-org/shop",
		"--evidence-url", "https://github.com/example-org/shop/actions/runs/1234567890/artifacts/42"}, extra...)...)
}

func noDraft(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(draftDir); !os.IsNotExist(err) {
		t.Errorf("초안 폴더가 생김: %v", err)
	}
}

func TestIssueDraftCommandGolden(t *testing.T) {
	fixture := draftRun(t)
	code, stdout, stderr := issueDraft("--evidence-ref", "endpoint:shop/post-api-orders", "--situation", "situation.txt")
	if code != exitOK || strings.Contains(stdout, "::warning::") {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	for _, name := range []string{"issue.json", "body.md"} {
		got := readFile(t, filepath.Join(draftDir, name))
		if want := readFile(t, filepath.Join(fixture, name)); got != want {
			t.Errorf("%s가 다름:\n%s", name, got)
		}
	}
}

func TestIssueDraftCommandMissing(t *testing.T) {
	draftRun(t)
	removeFile(t, "out/1234567890-1/triage.json")
	removeFile(t, ".github/CODEOWNERS")
	code, stdout, stderr := issueDraft()
	if code != exitOK || strings.Count(stdout, "::warning::") != 2 {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	if got := readFile(t, draftDir+"/body.md"); !strings.Contains(got, "분류하지 않음") || !strings.Contains(got, "정하지 못함") {
		t.Errorf("%s", got)
	}
}

func TestIssueDraftCommandSensitive(t *testing.T) {
	draftRun(t)
	writeFile(t, "situation.txt", "로그는 /Users/someone/server.log")
	code, _, stderr := issueDraft("--situation", "situation.txt")
	if code != exitUndecidable || !strings.Contains(stderr, "local_path") {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
	noDraft(t)
}

func TestIssueDraftCommandHidesValue(t *testing.T) {
	draftRun(t)
	const secret = "ghp_0123456789abcdefgh"
	writeFile(t, "situation.txt", "토큰 "+secret)
	code, stdout, stderr := issueDraft("--situation", "situation.txt")
	if code != exitUndecidable || !strings.Contains(stderr, "token") || strings.Contains(stdout+stderr, secret) {
		t.Errorf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	code, stdout, stderr = issueDraft("--trace-url", "https://example.com/t.zip?sig="+secret)
	if code != exitUsage || strings.Contains(stdout+stderr, secret) {
		t.Errorf("링크: 종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

func TestIssueDraftCommandExisting(t *testing.T) {
	draftRun(t)
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := issueDraft(); code != exitStore {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
	if entries, err := os.ReadDir(draftDir); err != nil || len(entries) != 0 {
		t.Errorf("있던 폴더에 씀: %v, %v", entries, err)
	}
}

// 다시 실행과 seed의 실행 폴더에는 증거 manifest와 보고서가 없을 수 있다. 읽지 못함(3)이 아니라 대상 아님(2)이다.
func TestIssueDraftCommandNotApproved(t *testing.T) {
	for _, mode := range []string{"rerun", "seed"} {
		t.Run(mode, func(t *testing.T) {
			draftRun(t)
			selection := readFile(t, "out/1234567890-1/selection.json")
			for _, r := range [][2]string{{`"1234567890-1"`, `"f1-r1"`}, {`"approved"`, `"` + mode + `"`}} {
				if !strings.Contains(selection, r[0]) {
					t.Fatalf("selection.json에 %s가 없음", r[0])
				}
				selection = strings.Replace(selection, r[0], r[1], 1)
			}
			writeFile(t, "out/f1-r1/selection.json", selection)
			code, _, stderr := exec("issue-draft", "--run", "f1-r1", "--tc", "demo-order", "--container", "example-org/shop",
				"--evidence-url", "https://github.com/example-org/shop/actions/runs/1/artifacts/2")
			if code != exitUsage || !strings.Contains(stderr, "approved 실행이 아님") {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			if _, err := os.Stat("out/f1-r1/_issue"); !os.IsNotExist(err) {
				t.Errorf("초안 폴더가 생김: %v", err)
			}
		})
	}
}

func TestIssueDraftCommandExitCodes(t *testing.T) {
	const run = "out/1234567890-1/"
	replace := func(path, old, new string) func(*testing.T) {
		return func(t *testing.T) { writeFile(t, path, strings.Replace(readFile(t, path), old, new, 1)) }
	}
	remove := func(path string) func(*testing.T) {
		return func(t *testing.T) { removeFile(t, path) }
	}
	for name, c := range map[string]struct {
		change func(*testing.T)
		want   int
	}{
		"case_changed":   {replace("tc/demo-order.yaml", "주문을 제출함", "주문을 취소함"), exitUsage},
		"case_removed":   {remove("tc/demo-order.yaml"), exitUsage},
		"not_in_results": {replace(run+"results.json", `"tc": "demo-order"`, `"tc": "demo-cart"`), exitUsage},
		"passed":         {replace(run+"results.json", `"verdict": "fail"`, `"verdict": "pass"`), exitUsage},

		"commit_command": {replace(run+"selection.json", "0123456789abcdef0123456789abcdef01234567", "x; echo y"), exitUsage},
		"file_command":   {replace(run+"selection.json", `"order.spec.ts"`, `"a.spec.ts && echo y"`), exitUsage},

		"no_selection":   {remove(run + "selection.json"), exitUndecidable},
		"other_run":      {replace(run+"selection.json", `"1234567890-1"`, `"other"`), exitUndecidable},
		"no_results":     {remove(run + "results.json"), exitUndecidable},
		"no_report":      {remove(run + "_raw/report.json"), exitUndecidable},
		"no_manifest":    {remove(run + "demo-order/manifest.json"), exitUndecidable},
		"other_manifest": {replace(run+"demo-order/manifest.json", `"demo-order"`, `"demo-cart"`), exitUndecidable},
		"broken_triage":  {replace(run+"triage.json", "{", "["), exitUndecidable},
		"other_triage":   {replace(run+"triage.json", "1234567890-1", "other"), exitUndecidable},
		"no_tc_folder": {func(t *testing.T) {
			if err := os.RemoveAll("tc"); err != nil {
				t.Fatal(err)
			}
		}, exitUndecidable},

		"body_too_large": {replace(run+"results.json", "cart.item_added", strings.Repeat("a", 65536)), exitStore},
	} {
		t.Run(name, func(t *testing.T) {
			draftRun(t)
			c.change(t)
			if code, _, stderr := issueDraft(); code != c.want {
				t.Errorf("종료 코드 %d, want %d: %s", code, c.want, stderr)
			}
			noDraft(t)
		})
	}
	t.Run("no_situation_file", func(t *testing.T) {
		draftRun(t)
		if code, _, _ := issueDraft("--situation", "none.txt"); code != exitUsage {
			t.Errorf("종료 코드 %d", code)
		}
		noDraft(t)
	})
}
