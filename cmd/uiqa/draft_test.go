package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/draft"
	"github.com/bot-loop/ui-qa/testcase"
)

const draftDoc = "# 상점\n\n## 주문\n\n상품마다 담기 버튼이 있다. 많이 주문하면 제한한다.\n"

const draftAnswer = `{"cases":[{"id":"demo-order","title":"주문한다","audience":"agent","section":"주문",
"steps":[{"text":"연필을 담는다","quote":"상품마다 담기 버튼이 있다","requests":["POST /api/cart"]}],
"gaps":[{"kind":"undefined","quote":"많이 주문하면 제한한다","question":"몇 개인지"}]}]}`

// draftRepo는 문서, 빈 tc/, 응답 파일이 있는 폴더로 옮긴다.
func draftRepo(t *testing.T, text string) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeFile(t, "specs/shop.md", draftDoc)
	if err := os.Mkdir("tc", 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(draft.Response{Text: text, Provider: "synthetic", RequestModel: "m", ResponseModel: "m"})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "response.json", string(data))
}

func draftArgs(extra ...string) []string {
	return append([]string{"draft", "--spec", "specs/shop.md", "--response", "response.json",
		"--bot-version", "abc123", "--trigger", "human"}, extra...)
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestDraftCommandWritesOnlyTC(t *testing.T) {
	draftRepo(t, draftAnswer)
	code, stdout, stderr := exec(draftArgs()...)
	if code != exitOK || !strings.Contains(stdout, "단계 1개, gaps 1개") || !strings.Contains(stdout, "::warning::gaps") {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	// 초안 파일과 span 말고는 만들지 않는다.
	if got := files(t, "."); !slices.Equal(got, []string{"out", "response.json", "specs", "tc"}) {
		t.Errorf("파일 %v", got)
	}
	if got := files(t, "tc"); !slices.Equal(got, []string{"demo-order.yaml"}) {
		t.Errorf("tc %v", got)
	}
	cases, problems, err := testcase.Load("tc")
	if err != nil || len(problems) != 0 || len(cases) != 1 || cases[0].Status != testcase.Draft {
		t.Fatal(cases, problems, err)
	}
	got := spans(t, spansPath)
	if len(got) != 1 || got[0]["bot.execution_status"] != "success" || got[0]["bot.uiqa.draft_cases"] != 1.0 ||
		got[0]["bot.uiqa.draft_gaps"] != 1.0 || got[0]["gen_ai.provider.name"] != "synthetic" {
		t.Errorf("span %v", got)
	}
}

func TestDraftCommandRejectedRecorded(t *testing.T) {
	for name, tt := range map[string]struct {
		answer   string
		setup    func(t *testing.T)
		provider any
	}{
		"invalid_response": {"```", func(*testing.T) {}, "synthetic"},
		"no_response_file": {draftAnswer, func(t *testing.T) {
			if err := os.Remove("response.json"); err != nil {
				t.Fatal(err)
			}
		}, nil},
		"existing_tc": {draftAnswer, func(t *testing.T) { writeFile(t, "tc/demo-order.yaml", "기존") }, "synthetic"},
	} {
		t.Run(name, func(t *testing.T) {
			draftRepo(t, tt.answer)
			tt.setup(t)
			before := files(t, "tc")
			code, stdout, stderr := exec(draftArgs()...)
			if code != exitUndecidable {
				t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
			}
			if got := files(t, "tc"); !slices.Equal(got, before) {
				t.Errorf("tc %v", got)
			}
			got := spans(t, spansPath)
			if len(got) != 1 || got[0]["bot.execution_status"] != "failure" || got[0]["bot.uiqa.reason"] != "response_invalid" ||
				got[0]["gen_ai.provider.name"] != tt.provider {
				t.Errorf("span %v", got)
			}
		})
	}
}

func TestDraftCommandUnreadableTCDirRecorded(t *testing.T) {
	draftRepo(t, draftAnswer)
	code, stdout, stderr := exec(draftArgs("--tc", "none")...)
	if code != exitUndecidable || !strings.Contains(stderr, "TC 폴더를 읽지 못함") {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	got := spans(t, spansPath)
	if len(got) != 1 || got[0]["bot.execution_status"] != "failure" || got[0]["bot.uiqa.reason"] != "tc_unreadable" ||
		got[0]["bot.task_key"] != "ui-qa/draft/shop" || got[0]["gen_ai.provider.name"] != nil {
		t.Errorf("span %v", got)
	}
	// span도 못 쓰면 쓰기 실패다.
	writeFile(t, "blocked", "")
	if code, _, stderr := exec(draftArgs("--tc", "none", "--out", filepath.Join("blocked", "spans.jsonl"))...); code != exitStore {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}

func TestDraftCommandReportsDroppedSteps(t *testing.T) {
	draftRepo(t, strings.Replace(draftAnswer, `"quote":"많이 주문하면 제한한다"`, `"quote":"상품마다 담기"`, 1))
	code, stdout, stderr := exec(draftArgs()...)
	if code != exitOK || !strings.Contains(stdout, "gap 인용과 겹쳐 지운 단계 1개") {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
}

func TestDraftCommandRejectsUnknownSection(t *testing.T) {
	draftRepo(t, strings.Replace(draftAnswer, `"section":"주문"`, `"section":"없는 절"`, 1))
	code, stdout, stderr := exec(draftArgs()...)
	if code != exitUndecidable || len(files(t, "tc")) != 0 {
		t.Fatalf("종료 코드 %d: %s%s", code, stdout, stderr)
	}
	if got := spans(t, spansPath); len(got) != 1 || got[0]["bot.uiqa.reason"] != "response_invalid" {
		t.Errorf("span %v", got)
	}
}

func TestDraftCommandStoreFailures(t *testing.T) {
	for name, answer := range map[string]string{"success": draftAnswer, "rejected": "x"} {
		t.Run("span_"+name, func(t *testing.T) {
			draftRepo(t, answer)
			writeFile(t, "blocked", "")
			code, _, stderr := exec(draftArgs("--out", filepath.Join("blocked", "spans.jsonl"))...)
			if code != exitStore {
				t.Fatalf("종료 코드 %d: %s", code, stderr)
			}
			if got := files(t, "tc"); len(got) != 0 {
				t.Errorf("TC가 남음 %v", got)
			}
		})
	}
	t.Run("span_invalid", func(t *testing.T) {
		draftRepo(t, draftAnswer)
		writeFile(t, "response.json", `{"text":"x","provider":"p","input_tokens":-1}`)
		if code, _, stderr := exec(draftArgs()...); code != exitStore {
			t.Fatalf("종료 코드 %d: %s", code, stderr)
		}
		noSpans(t)
	})
}

func TestDraftCommandInput(t *testing.T) {
	for name, tt := range map[string]struct {
		setup func(t *testing.T)
		args  []string
		code  int
	}{
		"missing_spec": {func(*testing.T) {}, draftArgs("--spec", "specs/none.md"), exitUsage},
		"outside_spec": {func(*testing.T) {}, draftArgs("--spec", "tc/shop.md"), exitUsage},
		"too_large": {func(t *testing.T) { writeFile(t, "specs/shop.md", strings.Repeat("a", draft.MaxDocument+1)) },
			draftArgs(), exitUsage},
		"symlink": {func(t *testing.T) {
			if err := os.Symlink("shop.md", "specs/link.md"); err != nil {
				t.Fatal(err)
			}
		}, draftArgs("--spec", "specs/link.md"), exitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			draftRepo(t, draftAnswer)
			tt.setup(t)
			if code, _, stderr := exec(tt.args...); code != tt.code {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			noSpans(t)
		})
	}
}

func TestDraftCommandRequest(t *testing.T) {
	draftRepo(t, draftAnswer)
	args := []string{"draft", "--spec", "specs/shop.md", "--request", "out/request.json"}
	if code, _, stderr := exec(args...); code != exitOK {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	data, err := os.ReadFile("out/request.json")
	if err != nil {
		t.Fatal(err)
	}
	var req draft.Request
	if err := json.Unmarshal(data, &req); err != nil || req.System == "" || !strings.Contains(req.User, "상품마다 담기 버튼이 있다") {
		t.Errorf("request %s %v", data, err)
	}
	// 있는 파일은 덮지 않는다.
	if code, _, _ := exec(args...); code != exitStore {
		t.Errorf("두 번째 종료 코드 %d", code)
	}
	noSpans(t)
}
