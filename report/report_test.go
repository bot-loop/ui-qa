package report

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	r, problems, err := Load("testdata/mixed.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Errorf("problems = %+v", problems)
	}
	if r.Version != "1.66.1" || r.ServerURL != "http://127.0.0.1:20941/healthz" || len(r.Tests) != 2 {
		t.Fatalf("report = %+v", r)
	}
	ok, failed := r.Tests[0], r.Tests[1]
	if ok.TC != "demo-open" || ok.Status != "passed" || ok.File != "a.spec.ts" || ok.Title != "통과" || ok.Retry != 0 {
		t.Errorf("tests[0] = %+v", ok)
	}
	if failed.TC != "demo-fail" || failed.Status != "failed" {
		t.Errorf("tests[1] = %+v", failed)
	}
	if ok.StartedAt.IsZero() || ok.Duration < time.Millisecond || ok.Duration > time.Minute {
		t.Errorf("startedAt=%v duration=%v", ok.StartedAt, ok.Duration)
	}
	got := map[string]Attachment{}
	for _, a := range ok.Attachments {
		got[a.Name] = a
	}
	if string(got["note"].Body) != "hi" || got["note"].Path != "" {
		t.Errorf("note = %+v", got["note"])
	}
	if got["trace"].Path == "" || got["trace"].Body != nil || got["trace"].ContentType != "application/zip" {
		t.Errorf("trace = %+v", got["trace"])
	}
}

func TestLoadRejects(t *testing.T) {
	for name, content := range map[string]string{
		"broken": `{"config":`,
		"empty":  `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := Load(path); err == nil {
				t.Error("오류가 없음")
			}
		})
	}
	if _, _, err := Load(filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Error("없는 파일이 통과함")
	}
}

// list.json은 1.66.1의 `playwright test --list --reporter=json` 출력이다.
func TestLoadSuites(t *testing.T) {
	r, _, err := Load("testdata/list.json")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, test := range r.Tests {
		got[test.TC] = test.File + "|" + strings.Join(append(slices.Clone(test.Suites), test.Title), "|")
	}
	want := map[string]string{
		"demo-open":  "seed.spec.ts|데모 상점을 연다",
		"demo-a":     "sub/list.spec.ts|제목",
		"demo-b":     "sub/list.spec.ts|제목 @smoke",
		"demo-order": "sub/list.spec.ts|주문 (a|b)|결제|제목 [1]+",
	}
	if !maps.Equal(got, want) {
		t.Errorf("tests = %q, want %q", got, want)
	}
}

// errors.json은 1.66.1의 실제 실패 보고서에서 로컬 경로를 지운 것이다.
func TestLoadErrors(t *testing.T) {
	r, _, err := Load("testdata/errors.json")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, test := range r.Tests {
		got[test.TC] = test.Errors
	}
	for tc, want := range map[string][]string{
		"goto-timeout": {"TimeoutError: page.goto: Timeout 500ms exceeded."},
		// 색 코드를 지운다.
		"click-test-timeout": {"Test timeout of 3000ms exceeded.", "Error: locator.click: Test timeout of 3000ms exceeded."},
		// 둘째 줄부터 있는 소스의 글자는 남지 않는다.
		"assertion":  {"Error: title"},
		"soft-twice": {"Error: expect(received).toBe(expected) // Object.is equality", "Error: expect(received).toBe(expected) // Object.is equality"},
		"passes":     nil,
	} {
		if !slices.Equal(got[tc], want) {
			t.Errorf("%s: %q", tc, got[tc])
		}
	}
}
