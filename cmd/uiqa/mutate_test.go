package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bot-loop/ui-qa/mutate"
)

const openPath = "e2e/expect/demo-open.yaml"

// hashes는 dir 아래 파일마다의 sha256이다.
func hashes(t *testing.T, dir string) map[string][sha256.Size]byte {
	t.Helper()
	out := map[string][sha256.Size]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = sha256.Sum256(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMutateCommandKeepsExpectations(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, openPath, openExpect)
	before := hashes(t, "e2e")

	code, stdout, stderr := exec("mutate", "--run", "r1", "--doc", "mutation.md")
	if code != exitOK {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	if want := "뒤집은 것 4개, 살아남음 0개, 재지 않은 TC 0개\n"; stdout != want {
		t.Errorf("stdout %q", stdout)
	}
	if !reflect.DeepEqual(hashes(t, "e2e"), before) {
		t.Error("기대값 폴더가 바뀜")
	}
	var result mutate.Report
	data, err := os.ReadFile("out/r1/mutation.json")
	if err == nil {
		err = json.Unmarshal(data, &result)
	}
	if err != nil || result.RunID != "r1" || len(result.Rows) != 4 {
		t.Errorf("mutation.json: %v %s", err, data)
	}
	doc, err := os.ReadFile("mutation.md")
	if err != nil || !strings.Contains(string(doc), "| demo-open | 4 | 4 | 0 | 0 |") {
		t.Errorf("문서: %v %s", err, doc)
	}
}

func TestMutateCommandSurvived(t *testing.T) {
	// 같은 이벤트가 앞뒤에 있는 로그에서는 순서를 바꿔도 통과한다.
	line := func(method, path, event string) string {
		return `{"time":"2026-01-02T03:04:05Z","test_id":"r1.demo-open.0","method":"` + method + `","path":"` + path +
			`","status":200,"event":"` + event + `"}` + "\n"
	}
	open, items := line("GET", "/", "page.viewed"), line("GET", "/api/items", "items.listed")
	judgeRun(t, open+items+open, spec{"demo-open", "passed"})
	writeFile(t, openPath, openExpect+"  - {method: GET, path: /api/items, status: 200, event: items.listed}\n")

	code, stdout, stderr := exec("mutate", "--run", "r1")
	if code != exitOK {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	for _, want := range []string{
		"survived demo-open event_order events[0..1]\n",
		"::warning::뒤집어도 통과: demo-open event_order events[0..1]\n",
		"뒤집은 것 9개, 살아남음 1개, 재지 않은 TC 0개\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout에 %q가 없음: %s", want, stdout)
		}
	}
}

func TestMutateCommandExitCodes(t *testing.T) {
	cases := []struct {
		name  string
		want  int
		setup func(t *testing.T)
		args  []string
		keep  string // 덮지 않아야 하는 파일
	}{
		{"unmeasured", exitUndecidable, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"}, spec{"demo-other", "passed"})
			writeFile(t, openPath, openExpect)
		}, nil, ""},
		{"nothing", exitUndecidable, func(t *testing.T) { judgeRun(t, openLine) }, nil, ""},
		{"no_report", exitUndecidable, func(t *testing.T) { t.Chdir(t.TempDir()) }, nil, ""},
		// judge가 막는 보고서는 재지 않는다. 막지 않으면 두 결과가 모두 통과해 0이 된다.
		{"duplicate_tc", exitUndecidable, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"}, spec{"demo-open", "passed"})
			writeFile(t, openPath, openExpect)
		}, nil, ""},
		{"bad_log", exitUndecidable, func(t *testing.T) {
			judgeRun(t, "{}\n", spec{"demo-open", "passed"})
		}, nil, ""},
		{"bad_tc", exitUndecidable, func(t *testing.T) { judgeRun(t, openLine, spec{"../x", "passed"}) }, nil, ""},
		{"bad_expectation", exitUsage, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"})
			writeFile(t, openPath, "version: 2\n")
		}, nil, ""},
		{"existing_result", exitStore, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"})
			writeFile(t, openPath, openExpect)
			writeFile(t, "out/r1/mutation.json", "앞 내용")
		}, nil, "out/r1/mutation.json"},
		{"existing_doc", exitStore, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"})
			writeFile(t, openPath, openExpect)
			writeFile(t, "mutation.md", "앞 내용")
		}, []string{"--doc", "mutation.md"}, "mutation.md"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.setup(t)
			code, stdout, stderr := exec(append([]string{"mutate", "--run", "r1"}, c.args...)...)
			if code != c.want {
				t.Errorf("종료 코드 %d, 기대 %d: %s%s", code, c.want, stdout, stderr)
			}
			if c.keep == "" {
				return
			}
			if data, err := os.ReadFile(c.keep); err != nil || string(data) != "앞 내용" {
				t.Errorf("%s를 덮어씀: %v %s", c.keep, err, data)
			}
		})
	}
}

// --doc 자리에 쓸 수 없으면 mutation.json도 남기지 않는다.
func TestMutateCommandDocBlocked(t *testing.T) {
	cases := map[string]struct {
		doc   string
		setup func(t *testing.T)
	}{
		"existing": {"mutation.md", func(t *testing.T) { writeFile(t, "mutation.md", "앞 내용") }},
		"dangling_symlink": {"mutation.md", func(t *testing.T) {
			if err := os.Symlink("none", "mutation.md"); err != nil {
				t.Fatal(err)
			}
		}},
		"parent_is_file": {"file/mutation.md", func(t *testing.T) { writeFile(t, "file", "") }},
		"parent_missing": {"none/mutation.md", func(*testing.T) {}},
		"parent_dangling_symlink": {"docs/mutation.md", func(t *testing.T) {
			if err := os.Symlink("none", "docs"); err != nil {
				t.Fatal(err)
			}
		}},
		// filepath.Dir은 "."로 줄이지만 운영체제는 없는 none을 지나가지 못한다.
		"missing_then_parent": {"none/../mutation.md", func(*testing.T) {}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			judgeRun(t, openLine, spec{"demo-open", "passed"})
			writeFile(t, openPath, openExpect)
			c.setup(t)
			code, _, stderr := exec("mutate", "--run", "r1", "--doc", c.doc)
			if code != exitStore {
				t.Errorf("종료 코드 %d: %s", code, stderr)
			}
			if _, err := os.Lstat("out/r1/mutation.json"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("mutation.json이 생김: %v", err)
			}
		})
	}
}

// 상위 폴더를 만든 뒤에는 지울 것 없이 그대로 다시 실행할 수 있다.
func TestMutateCommandDocParentRetry(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, openPath, openExpect)
	args := []string{"mutate", "--run", "r1", "--doc", "docs/new/mutation.md"}
	if code, _, stderr := exec(args...); code != exitStore {
		t.Fatalf("종료 코드 %d: %s", code, stderr)
	}
	if err := os.MkdirAll("docs/new", 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := exec(args...); code != exitOK {
		t.Fatalf("다시 실행: 종료 코드 %d: %s", code, stderr)
	}
	for _, path := range []string{"out/r1/mutation.json", "docs/new/mutation.md"} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
}

func TestMutateCommandExpectPath(t *testing.T) {
	judgeRun(t, openLine, spec{"demo-open", "passed"})
	writeFile(t, openPath, openExpect)
	if code, _, stderr := exec("mutate", "--run", "r1", "--expect", "e2e/expcet"); code != exitUsage {
		t.Errorf("종료 코드 %d: %s", code, stderr)
	}
}
