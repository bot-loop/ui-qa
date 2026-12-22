package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/report"
)

// deadline은 Test에 넘어온 상한을 남기는 가짜다.
type deadline struct {
	fake
	left    time.Duration
	testErr error
}

func (d *deadline) Test(ctx context.Context, grep string) (bool, error) {
	if at, ok := ctx.Deadline(); ok {
		d.left = time.Until(at)
	}
	passed, _ := d.fake.Test(ctx, grep)
	return passed, d.testErr
}

// rerunConfig는 aa, bb를 고른 실행 r1이 있는 out/ 폴더와 실패한 TC를 만든다.
func rerunConfig(t *testing.T, failed ...report.Test) (RerunConfig, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	original := Selection{
		Version: 1, RunID: "r1", Mode: ModeApproved,
		TCs: []Selected{{"aa", "aa-digest", "aa.spec.ts", "제목 aa"}, {"bb", "bb-digest", "bb.spec.ts", "제목 bb"}},
	}
	if err := WriteNew(filepath.Join(out, "r1", "selection.json"), original); err != nil {
		t.Fatal(err)
	}
	if err := WriteNew(filepath.Join(out, "r1", "results.json"), map[string]string{"run_id": "r1"}); err != nil {
		t.Fatal(err)
	}
	return RerunConfig{
		RunID: "r1", OutDir: out, Failed: failed,
		Now: func() time.Time { return time.Date(2026, 12, 23, 9, 0, 0, 0, time.FixedZone("KST", 9*3600)) },
	}, out
}

func hashes(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	sums := map[string][32]byte{}
	for _, name := range []string{"selection.json", "results.json"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		sums[name] = sha256.Sum256(data)
	}
	return sums
}

func TestRerunKeepsOriginal(t *testing.T) {
	c, out := rerunConfig(t, test("bb"))
	before := hashes(t, filepath.Join(out, "r1"))
	p := &deadline{fake: fake{matched: listed(test("bb"))}}
	// 다시 실행에서도 실패한 것은 오류가 아니다.
	if err := Rerun(t.Context(), p, c); err != nil {
		t.Fatal(err)
	}
	if after := hashes(t, filepath.Join(out, "r1")); after["results.json"] != before["results.json"] ||
		after["selection.json"] != before["selection.json"] {
		t.Error("원래 실행의 파일이 바뀜")
	}
	if len(p.ran) != 1 || p.ran[0] != Grep([]report.Test{test("bb")}) || p.left <= 0 || p.left > 5*time.Minute {
		t.Errorf("ran %q, 상한 %v", p.ran, p.left)
	}
	data, err := os.ReadFile(filepath.Join(out, "r1-r1", "selection.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got Selection
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.RunID != "r1-r1" || got.Mode != ModeRerun || got.RerunOf != "r1" || got.Environment.Commit != "abc" ||
		!got.StartedAt.Equal(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)) ||
		len(got.TCs) != 1 || got.TCs[0] != (Selected{"bb", "bb-digest", "bb.spec.ts", "제목 bb"}) {
		t.Errorf("selection = %+v", got)
	}
}

func TestRerunRefusesExtraMatch(t *testing.T) {
	c, out := rerunConfig(t, test("aa"))
	p := &fake{matched: listed(test("aa"), test("bb"))}
	if err := Rerun(t.Context(), p, c); err == nil || len(p.ran) != 0 {
		t.Errorf("err = %v, ran %q", err, p.ran)
	}
	if _, err := os.Stat(filepath.Join(out, "r1-r1")); err == nil {
		t.Error("선택을 남김")
	}
}

func TestRerunErrors(t *testing.T) {
	boom := errors.New("보고서 없음")
	for name, run := range map[string]func(t *testing.T) error{
		"not_selected": func(t *testing.T) error {
			c, _ := rerunConfig(t, test("cc"))
			return Rerun(t.Context(), &fake{matched: listed(test("cc"))}, c)
		},
		"no_selection": func(t *testing.T) error {
			c, _ := rerunConfig(t, test("aa"))
			c.OutDir = t.TempDir()
			return Rerun(t.Context(), &fake{matched: listed(test("aa"))}, c)
		},
		"rerun_of_rerun": func(t *testing.T) error {
			c, _ := rerunConfig(t, test("aa"))
			c.RunID = "r1-r1"
			return Rerun(t.Context(), &fake{}, c)
		},
		"test_error": func(t *testing.T) error {
			c, _ := rerunConfig(t, test("aa"))
			return Rerun(t.Context(), &deadline{fake: fake{matched: listed(test("aa"))}, testErr: boom}, c)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(t); err == nil || errors.Is(err, ErrStore) {
				t.Errorf("err = %v", err)
			}
		})
	}
	t.Run("existing", func(t *testing.T) {
		c, _ := rerunConfig(t, test("aa"))
		p := &fake{matched: listed(test("aa"))}
		if err := Rerun(t.Context(), p, c); err != nil {
			t.Fatal(err)
		}
		if err := Rerun(t.Context(), p, c); !errors.Is(err, ErrStore) || len(p.ran) != 1 {
			t.Errorf("err = %v, ran %q", err, p.ran)
		}
	})
}

func TestRerunID(t *testing.T) {
	long := strings.Repeat("a", 37)
	for name, c := range map[string]struct{ in, want string }{
		"plain":         {"1234567890-1", "1234567890-1-r1"},
		"limit":         {long, long + "-r1"},
		"too_long":      {long + "a", ""},
		"already_rerun": {"r1-r1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := RerunID(c.in)
			if got != c.want || (err == nil) != (c.want != "") {
				t.Errorf("RerunID(%q) = %q, %v", c.in, got, err)
			}
		})
	}
}
