package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
)

func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type fixture struct {
	runDir string
	report report.Report
	run    judge.Run
}

// newFixture는 trace, 영상, 화면 첨부가 있는 통과한 TC 하나의 실행이다.
func newFixture(t *testing.T) fixture {
	t.Helper()
	runDir := filepath.Join(t.TempDir(), "r1")
	artifacts := filepath.Join(runDir, "_raw", "artifacts", "a")
	return fixture{
		runDir: runDir,
		report: report.Report{ServerURL: "http://127.0.0.1:20930/healthz", Tests: []report.Test{{
			TC: "demo-open", Status: "passed", Attachments: []report.Attachment{
				{Name: "trace", Path: writeFile(t, filepath.Join(artifacts, "trace.zip"), "TRACE")},
				{Name: "video", Path: writeFile(t, filepath.Join(artifacts, "video.webm"), "VIDEO")},
				{Name: "screen:home", Body: []byte("PNG")},
			},
		}}},
		run: judge.Run{RunID: "r1", Results: []judge.Result{{
			TC: "demo-open", ScreenStatus: "passed", Verdict: judge.Pass, LogLines: []string{`{"a":1}`, `{"a":2}`},
		}}},
	}
}

func (f fixture) collect() ([]Manifest, error) { return Collect(f.runDir, f.report, f.run) }

// without은 첫 테스트의 첨부에서 name을 뺀다.
func (f fixture) without(name string) {
	test := &f.report.Tests[0]
	test.Attachments = slices.DeleteFunc(test.Attachments, func(a report.Attachment) bool { return a.Name == name })
}

func (f fixture) noFolder(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(f.runDir, "demo-open")); !os.IsNotExist(err) {
		t.Errorf("TC 폴더가 남음: %v", err)
	}
}

func names(files []File) []string {
	list := make([]string, len(files))
	for i, f := range files {
		list[i] = f.Name
	}
	return list
}

func TestCollect(t *testing.T) {
	f := newFixture(t)
	manifests, err := f.collect()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.runDir, "demo-open")
	want := map[string]string{
		"trace.zip": "TRACE", "video.webm": "VIDEO", "screens/home.png": "PNG",
		"server-log.jsonl": "{\"a\":1}\n{\"a\":2}\n",
	}
	for name, text := range want {
		if got := readFile(t, filepath.Join(dir, name)); got != text {
			t.Errorf("%s = %q", name, got)
		}
	}
	var verdict judge.Result
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "verdict.json"))), &verdict); err != nil ||
		verdict.TC != "demo-open" || verdict.Verdict != judge.Pass {
		t.Errorf("verdict.json = %+v, %v", verdict, err)
	}
	var m Manifest
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "manifest.json"))), &m); err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"trace.zip", "video.webm", "server-log.jsonl", "verdict.json", "screens/home.png"}
	if m.RunID != "r1" || m.TC != "demo-open" || !slices.Equal(names(m.Files), wantNames) || len(m.Missing) != 0 {
		t.Errorf("manifest = %+v", m)
	}
	for _, file := range m.Files {
		text := readFile(t, filepath.Join(dir, file.Name))
		sum := sha256.Sum256([]byte(text))
		if file.Size != int64(len(text)) || file.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("%s: 크기나 sha256이 다름 %+v", file.Name, file)
		}
	}
	if len(manifests) != 1 || !slices.Equal(names(manifests[0].Files), wantNames) {
		t.Errorf("반환값 %+v", manifests)
	}
}

// 화면을 여러 개 연 테스트는 영상이 여럿이다. 같은 이름의 첨부를 버리거나 덮지 않는다.
func TestCollectRepeatedAttachments(t *testing.T) {
	f := newFixture(t)
	second := writeFile(t, filepath.Join(f.runDir, "_raw", "artifacts", "a", "video-1.webm"), "VIDEO2")
	test := &f.report.Tests[0]
	test.Attachments = append(test.Attachments,
		report.Attachment{Name: "video", Path: second}, report.Attachment{Name: "screen:home", Body: []byte("PNG2")})
	if _, err := f.collect(); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"video.webm": "VIDEO", "video.2.webm": "VIDEO2", "screens/home.png": "PNG", "screens/home.2.png": "PNG2",
	} {
		if got := readFile(t, filepath.Join(f.runDir, "demo-open", name)); got != text {
			t.Errorf("%s = %q", name, got)
		}
	}
}

func TestCollectEmptyLog(t *testing.T) {
	f := newFixture(t)
	f.run.Results[0].LogLines = nil
	if _, err := f.collect(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(f.runDir, "demo-open", "server-log.jsonl")); got != "" {
		t.Errorf("빈 파일이어야 함: %q", got)
	}
}

func TestCollectMissing(t *testing.T) {
	cases := map[string]struct {
		status, drop, missing string
		want                  error
	}{
		"passed_no_trace": {"passed", "trace", "trace.zip", ErrIncomplete},
		"passed_no_video": {"passed", "video", "video.webm", ErrIncomplete},
		"failed_no_video": {"failed", "video", "video.webm", nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.run.Results[0].ScreenStatus = c.status
			f.without(c.drop)
			manifests, err := f.collect()
			if !errors.Is(err, c.want) {
				t.Errorf("오류 %v, want %v", err, c.want)
			}
			if len(manifests) != 1 || len(manifests[0].Missing) != 1 || manifests[0].Missing[0].Name != c.missing {
				t.Fatalf("manifest = %+v", manifests)
			}
			text := readFile(t, filepath.Join(f.runDir, "demo-open", "manifest.json"))
			if !strings.Contains(text, `"name": "`+c.missing+`"`) {
				t.Errorf("manifest.json에 없는 파일이 없음: %s", text)
			}
		})
	}
}

// 내용이 없는 첨부는 증거가 아니다. 파일을 만들지 않고 missing에 적는다.
func TestCollectEmptyAttachment(t *testing.T) {
	cases := map[string]struct {
		status, attachment, missing string
		body                        []byte
		file                        bool
		want                        error
	}{
		"trace_no_path_no_body": {status: "passed", attachment: "trace", missing: "trace.zip", want: ErrIncomplete},
		"video_no_path_no_body": {status: "passed", attachment: "video", missing: "video.webm", want: ErrIncomplete},
		"video_empty_body":      {status: "passed", attachment: "video", missing: "video.webm", body: []byte{}, want: ErrIncomplete},
		"trace_empty_file":      {status: "passed", attachment: "trace", missing: "trace.zip", file: true, want: ErrIncomplete},
		"screen_no_path_no_body": {status: "passed", attachment: "screen:home", missing: "screens/home.png",
			want: ErrIncomplete},
		"failed_trace": {status: "failed", attachment: "trace", missing: "trace.zip"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.run.Results[0].ScreenStatus = c.status
			empty := report.Attachment{Name: c.attachment, Body: c.body}
			if c.file {
				empty.Path = writeFile(t, filepath.Join(f.runDir, "_raw", "artifacts", "a", "empty"), "")
			}
			attachments := f.report.Tests[0].Attachments
			attachments[slices.IndexFunc(attachments, func(a report.Attachment) bool { return a.Name == c.attachment })] = empty
			manifests, err := f.collect()
			if !errors.Is(err, c.want) {
				t.Errorf("오류 %v, want %v", err, c.want)
			}
			if len(manifests) != 1 || len(manifests[0].Missing) != 1 || manifests[0].Missing[0].Name != c.missing ||
				manifests[0].Missing[0].Reason != c.attachment+" 첨부가 비었음" || slices.Contains(names(manifests[0].Files), c.missing) {
				t.Fatalf("manifest = %+v", manifests)
			}
			if _, err := os.Lstat(filepath.Join(f.runDir, "demo-open", c.missing)); !os.IsNotExist(err) {
				t.Errorf("빈 파일이 남음: %v", err)
			}
		})
	}
}

func TestCollectRejectsNonLoopback(t *testing.T) {
	for _, server := range []string{
		"", "http://localhost:20930", "http://10.0.0.1:20930", "http://127.0.0.1.example.com",
		"http://127.0.0.1@example.com", "http://[::1]:20930", "127.0.0.1:20930",
	} {
		f := newFixture(t)
		f.report.ServerURL = server
		if _, err := f.collect(); !errors.Is(err, ErrRefused) {
			t.Errorf("%q: 오류 %v", server, err)
		}
		f.noFolder(t)
	}
}

func TestCollectRejectsMismatch(t *testing.T) {
	cases := map[string]func(f *fixture){
		"bad_tc": func(f *fixture) {
			f.report.Tests[0].TC, f.run.Results[0].TC = "../x", "../x"
		},
		"other_tc":        func(f *fixture) { f.run.Results[0].TC = "demo-other" },
		"no_result":       func(f *fixture) { f.run.Results = nil },
		"extra_result":    func(f *fixture) { f.run.Results = append(f.run.Results, f.run.Results[0]) },
		"duplicate_tests": func(f *fixture) { f.report.Tests = append(f.report.Tests, f.report.Tests[0]) },
		"duplicate_both": func(f *fixture) {
			other := f.report.Tests[0]
			other.TC = "demo-other"
			f.report.Tests = append(f.report.Tests, other)
			f.run.Results = append(f.run.Results, f.run.Results[0])
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			change(&f)
			if _, err := f.collect(); !errors.Is(err, ErrRefused) {
				t.Errorf("오류 %v", err)
			}
			f.noFolder(t)
		})
	}
}

func TestCollectRejectsOutsidePath(t *testing.T) {
	// attach는 trace 첨부의 경로를 정한다.
	cases := map[string]func(t *testing.T, f fixture, outside string) string{
		"absolute": func(_ *testing.T, _ fixture, outside string) string { return outside },
		"run_dir": func(t *testing.T, f fixture, _ string) string {
			return writeFile(t, filepath.Join(f.runDir, "_raw", "server.jsonl"), "x")
		},
		"dot_dot": func(_ *testing.T, f fixture, outside string) string {
			rel, _ := filepath.Rel(filepath.Join(f.runDir, "_raw", "artifacts"), outside)
			return f.runDir + "/_raw/artifacts/" + rel
		},
		"symlink": func(t *testing.T, f fixture, outside string) string {
			link := filepath.Join(f.runDir, "_raw", "artifacts", "link.zip")
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			return link
		},
		"symlinked_artifacts": func(t *testing.T, f fixture, outside string) string {
			artifacts := filepath.Join(f.runDir, "_raw", "artifacts")
			if err := os.RemoveAll(artifacts); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Dir(outside), artifacts); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(artifacts, filepath.Base(outside))
		},
		// 일반 파일이 아닌 것을 열면 멈추거나 끝없이 읽을 수 있다.
		"fifo": func(t *testing.T, f fixture, _ string) string {
			fifo := filepath.Join(f.runDir, "_raw", "artifacts", "fifo")
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- os.WriteFile(fifo, []byte("x"), 0o600) }()
			t.Cleanup(func() {
				// 쓰는 쪽이 아직 열기를 기다리면 읽는 쪽을 열어 풀어 준다.
				r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
				if err != nil {
					return
				}
				select {
				case err := <-done:
					if err != nil {
						t.Log(err)
					}
				case <-time.After(5 * time.Second):
					t.Error("FIFO에 쓰는 goroutine이 끝나지 않음")
				}
				_ = r.Close()
			})
			return fifo
		},
		"directory": func(_ *testing.T, f fixture, _ string) string {
			return filepath.Join(f.runDir, "_raw", "artifacts", "a")
		},
	}
	for name, attach := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			outside := writeFile(t, filepath.Join(t.TempDir(), "secret"), "SECRET")
			f.report.Tests[0].Attachments = []report.Attachment{{Name: "trace", Path: attach(t, f, outside)}}
			if _, err := f.collect(); err == nil {
				t.Error("오류가 없음")
			}
			f.noFolder(t)
		})
	}
}

func TestCollectRejectsScreenName(t *testing.T) {
	f := newFixture(t)
	f.report.Tests[0].Attachments = []report.Attachment{{Name: "screen:../../x", Body: []byte("PNG")}}
	if _, err := f.collect(); err == nil || !strings.Contains(err.Error(), "화면 이름") {
		t.Errorf("오류 %v", err)
	}
	f.noFolder(t)
}

func TestCollectExistingDir(t *testing.T) {
	f := newFixture(t)
	old := writeFile(t, filepath.Join(f.runDir, "demo-open", "old.txt"), "old")
	if _, err := f.collect(); !errors.Is(err, os.ErrExist) {
		t.Errorf("오류 %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(old))
	if err != nil || len(entries) != 1 || readFile(t, old) != "old" {
		t.Errorf("앞의 증거를 바꿈: %v %v", entries, err)
	}
}

func TestCollectSizeLimit(t *testing.T) {
	if defaultLimits != (limits{file: 104857600, run: 1073741824}) {
		t.Errorf("상한은 파일 100MiB, 실행 1GiB: %+v", defaultLimits)
	}
	// fixture에서 가장 큰 파일은 verdict.json이다. 전체 크기를 재서 경계를 정한다.
	manifests, err := newFixture(t).collect()
	if err != nil {
		t.Fatal(err)
	}
	var largest, total int64
	for _, file := range manifests[0].Files {
		largest, total = max(largest, file.Size), total+file.Size
	}
	cases := map[string]struct {
		limit limits
		ok    bool
	}{
		"at_limit":  {limits{file: largest, run: total}, true},
		"file_over": {limits{file: largest - 1, run: total}, false},
		"run_over":  {limits{file: largest, run: total - 1}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			_, err := collect(f.runDir, f.report, f.run, c.limit)
			if (err == nil) != c.ok {
				t.Errorf("오류 %v", err)
			}
			if !c.ok {
				f.noFolder(t)
			}
		})
	}
	// 실행 전체의 상한은 TC를 넘어 합친다. 끝난 TC의 폴더는 남긴다.
	t.Run("across_tests", func(t *testing.T) {
		f := newFixture(t)
		other := f.report.Tests[0]
		other.TC = "demo-other"
		f.report.Tests = append(f.report.Tests, other)
		result := f.run.Results[0]
		result.TC = "demo-other"
		f.run.Results = append(f.run.Results, result)
		manifests, err := collect(f.runDir, f.report, f.run, limits{file: total, run: total + 1})
		if err == nil || len(manifests) != 1 {
			t.Errorf("manifest %d개, 오류 %v", len(manifests), err)
		}
		if _, err := os.Stat(filepath.Join(f.runDir, "demo-other")); !os.IsNotExist(err) {
			t.Errorf("만들던 폴더가 남음: %v", err)
		}
		readFile(t, filepath.Join(f.runDir, "demo-open", "manifest.json"))
	})
}
