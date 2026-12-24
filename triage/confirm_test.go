package triage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfirmed(t *testing.T) {
	c, err := LoadConfirmed("testdata/2026-W52.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.Week != (Week{2026, 52}) || len(c.Entries) != 2 ||
		c.Entries[0] != (Entry{"1234567890-1", "demo-order", Product, "주문 API가 500을 돌려줌", ""}) || c.Entries[1].TC != RunTC {
		t.Errorf("확정 %+v", c)
	}
	if _, err := LoadConfirmed(filepath.Join(t.TempDir(), "2026-W52.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("없는 파일: %v", err)
	}

	const head = "version: 1\nweek: 2026-W52\n"
	const row = "  - {run: r1, tc: demo-a, cause: flaky, note: 메모}\n"
	const good = head + "confirmed:\n" + row
	change := func(old, new string) string { return strings.Replace(good, old, new, 1) }
	for name, c := range map[string]struct {
		file, content, want string // want가 비면 통과
	}{
		"ok":              {"2026-W52", good, ""},
		"empty_list":      {"2026-W52", head + "confirmed: []\n", ""},
		"week_53":         {"2026-W53", "version: 1\nweek: 2026-W53\nconfirmed: []\n", ""},
		"note_200":        {"2026-W52", change("메모", strings.Repeat("가", 200)), ""},
		"unclassified":    {"2026-W52", change("flaky", "unclassified"), "cause"},
		"unknown_cause":   {"2026-W52", change("flaky", "bug"), "cause"},
		"unknown_field":   {"2026-W52", change("note: 메모", "note: 메모, by: x"), "by"},
		"unknown_top":     {"2026-W52", good + "extra: 1\n", "extra"},
		"duplicate":       {"2026-W52", good + row, "반복"},
		"duplicate_key":   {"2026-W52", change("tc: demo-a", "tc: demo-a, tc: demo-b"), "tc"},
		"week_mismatch":   {"2026-W51", good, "파일 이름"},
		"week_53_missing": {"2025-W53", "version: 1\nweek: 2025-W53\nconfirmed: []\n", "없는 주"},
		"week_format":     {"w52", "version: 1\nweek: w52\nconfirmed: []\n", "형식"},
		"no_version":      {"2026-W52", change("version: 1\n", ""), "version"},
		"two_documents":   {"2026-W52", good + "---\n" + good, "document"},
		"bad_run":         {"2026-W52", change("run: r1", "run: ../r1"), "run"},
		"rerun":           {"2026-W52", change("run: r1", "run: r1-r1"), "원래 실행"},
		"bad_tc":          {"2026-W52", change("demo-a", "Demo"), "tc"},
		"no_note":         {"2026-W52", change(", note: 메모", ""), "note"},
		"two_line_note":   {"2026-W52", change("note: 메모", `note: "a\nb"`), "note"},
		"long_note":       {"2026-W52", change("메모", strings.Repeat("가", 201)), "note"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), c.file+".yaml")
			if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadConfirmed(path)
			if c.want == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("오류 %v", err)
			}
		})
	}
}
