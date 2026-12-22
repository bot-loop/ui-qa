package report

import (
	"os"
	"path/filepath"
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
