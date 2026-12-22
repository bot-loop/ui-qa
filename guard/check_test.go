package guard

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type want struct {
	Violations []string  `json:"violations"`
	Selectors  []string  `json:"selectors"`
	Review     []string  `json:"review"`
	Repair     *[]string `json:"repair"` // CheckRepair의 위반. 없으면 TestCheckRepair에서 뺀다
}

// readSide는 testdata의 base/나 head/를 읽는다. 빈 쪽은 '.keep'만 둔다.
func readSide(t *testing.T, dir string) Files {
	t.Helper()
	files := Files{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || name == ".keep" {
			return err
		}
		files[name], err = os.ReadFile(filepath.Join(dir, name))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func cases(t *testing.T, run func(t *testing.T, base, head Files, w want)) {
	t.Helper()
	dirs, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		t.Run(d.Name(), func(t *testing.T) {
			dir := filepath.Join("testdata", d.Name())
			raw, err := os.ReadFile(filepath.Join(dir, "want.json"))
			if err != nil {
				t.Fatal(err)
			}
			var w want
			if err := json.Unmarshal(raw, &w); err != nil {
				t.Fatal(err)
			}
			run(t, readSide(t, filepath.Join(dir, "base")), readSide(t, filepath.Join(dir, "head")), w)
		})
	}
}

func equal(t *testing.T, label string, got []Finding, want []string) {
	t.Helper()
	if got == nil {
		t.Errorf("%s가 nil", label)
	}
	s := []string{}
	for _, f := range got {
		s = append(s, fmt.Sprintf("%s %s:%d", f.Code, f.Path, f.Line))
	}
	if !slices.Equal(s, want) {
		t.Errorf("%s = %q, want %q", label, s, want)
	}
}

func TestCheck(t *testing.T) {
	cases(t, func(t *testing.T, base, head Files, w want) {
		r, err := Check(t.Context(), base, head)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "violations", r.Violations, w.Violations)
		equal(t, "selectors", r.Selectors, w.Selectors)
		equal(t, "review", r.Review, w.Review)
	})
}

func TestCheckRepair(t *testing.T) {
	cases(t, func(t *testing.T, base, head Files, w want) {
		if w.Repair == nil {
			return
		}
		r, err := CheckRepair(t.Context(), base, head)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "violations", r.Violations, *w.Repair)
		equal(t, "review", r.Review, []string{})
	})
}

func TestFindingText(t *testing.T) {
	base := Files{"e2e/tests/a.spec.ts": []byte("await page.fill('a', '1');\n")}
	head := Files{"e2e/tests/a.spec.ts": []byte("await page.fill('a', '2');\n")}
	r, err := Check(t.Context(), base, head)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Review) != 1 || r.Review[0].Before != "await page.fill('a', '1');" || r.Review[0].After != "await page.fill('a', '2');" {
		t.Errorf("review = %+v", r.Review)
	}
}

// git이 실패하면 통과가 아니라 오류다.
func TestCheckGitMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	base := Files{"e2e/tests/a.spec.ts": []byte("a;\n")}
	head := Files{"e2e/tests/a.spec.ts": []byte("b;\n")}
	for _, check := range []func() (Report, error){
		func() (Report, error) { return Check(t.Context(), base, head) },
		func() (Report, error) { return CheckRepair(t.Context(), base, head) },
	} {
		if _, err := check(); err == nil {
			t.Errorf("err = %v", err)
		}
	}
}
