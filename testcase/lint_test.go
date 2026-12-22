package testcase

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const doc = "# 상점\n\n## 주문\n\n담기 버튼이\n있다\n\n```sh\n# 코드 안\n```\n"

const expectation = `version: 1
tc: demo-order
ordered: false
events:
  - {method: POST, path: /api/cart, status: 201, event: cart.item_added}
`

// lintRepo는 TC 하나와 출처 문서가 있는 저장소를 만든다.
func lintRepo(t *testing.T, tc string) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "specs", "demo-shop.md"), doc)
	write(t, filepath.Join(root, "tc", "demo-order.yaml"), tc)
	return root
}

func lint(t *testing.T, root string) []string {
	t.Helper()
	cases, problems, err := Load(filepath.Join(root, "tc"))
	if err != nil {
		t.Fatal(err)
	}
	more, err := Lint(root, cases)
	if err != nil {
		t.Fatal(err)
	}
	return codes(append(problems, more...))
}

func TestLint(t *testing.T) {
	approved := replace(t, "status: draft", "status: approved")
	withExpect := func(t *testing.T, root string) {
		write(t, filepath.Join(root, "e2e", "expect", "demo-order.yaml"), expectation)
	}
	gap := "gaps: [{kind: undefined, question: q}]\n"
	section := func(s string) string {
		return replace(t, "demo-shop.md}", "demo-shop.md, section: '"+s+"'}")
	}
	const e, w = "error ", "warning "
	const file = " demo-order.yaml"
	for name, c := range map[string]struct {
		tc    string
		setup func(t *testing.T, root string)
		want  []string
	}{
		"draft":    {valid, nil, nil},
		"approved": {approved, withExpect, nil},
		"invalid":  {valid + "x: 1\n", nil, []string{e + "invalid" + file}},
		"unexpected_file": {valid, func(t *testing.T, root string) {
			write(t, filepath.Join(root, "tc", "note.txt"), "")
			write(t, filepath.Join(root, "tc", "README.md"), "")
		}, []string{e + "unexpected_file note.txt"}},
		"subfolder": {valid, func(t *testing.T, root string) {
			write(t, filepath.Join(root, "tc", "sub", "a.yaml"), valid)
		}, []string{e + "unexpected_file sub"}},
		"link": {valid, func(t *testing.T, root string) {
			if err := os.Symlink("demo-order.yaml", filepath.Join(root, "tc", "other.yaml")); err != nil {
				t.Fatal(err)
			}
		}, []string{e + "unexpected_file other.yaml"}},
		"reserved_id": {valid, func(t *testing.T, root string) {
			write(t, filepath.Join(root, "tc", "demo-open.yaml"), strings.ReplaceAll(valid, "demo-order", "demo-open"))
		}, []string{e + "reserved_id demo-open.yaml"}},
		"source_missing": {replace(t, "specs/demo-shop.md", "specs/none.md"), nil, []string{e + "source_missing" + file}},
		"source_outside": {replace(t, "specs/demo-shop.md", "../outside.md"), func(t *testing.T, root string) {
			write(t, filepath.Join(root, "..", "outside.md"), doc)
		}, []string{e + "invalid" + file}},
		"source_absolute": {replace(t, "specs/demo-shop.md", "/etc/hosts.md"), nil, []string{e + "invalid" + file}},
		"source_symlink": {replace(t, "specs/demo-shop.md", "specs/link.md"), func(t *testing.T, root string) {
			if err := os.Symlink("demo-shop.md", filepath.Join(root, "specs", "link.md")); err != nil {
				t.Fatal(err)
			}
		}, []string{e + "invalid" + file}},
		"source_linked_folder": {replace(t, "specs/demo-shop.md", "out/outside.md"), func(t *testing.T, root string) {
			outside := t.TempDir()
			write(t, filepath.Join(outside, "outside.md"), doc)
			if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
				t.Fatal(err)
			}
		}, []string{e + "invalid" + file}},
		"section":         {section("주문"), nil, nil},
		"section_missing": {section("주"), nil, []string{e + "section_missing" + file}},
		"section_in_code": {section("코드 안"), nil, []string{e + "section_missing" + file}},
		"quote_spaces":    {replace(t, "text: 담는다", "text: 담는다\n    quote: 담기  버튼이 있다"), nil, nil},
		"quote_missing": {replace(t, "text: 담는다", "text: 담는다\n    quote: 없는 문구"), nil,
			[]string{w + "quote_missing" + file}},
		"gap_quote_missing": {valid + "gaps: [{kind: conflict, quote: 없는 문구, question: q}]\n", nil,
			[]string{w + "quote_missing" + file, w + "gaps" + file}},
		"gaps":               {valid + gap, nil, []string{w + "gaps" + file}},
		"approved_gaps":      {approved + gap, withExpect, []string{e + "approved_gaps" + file}},
		"approved_no_steps":  {strings.Replace(approved, "steps:\n  - text: 담는다\n", "", 1), withExpect, []string{e + "approved_no_steps" + file}},
		"approved_no_expect": {approved, nil, []string{e + "expect_missing" + file}},
		"expect_invalid": {valid, func(t *testing.T, root string) {
			write(t, filepath.Join(root, "e2e", "expect", "demo-order.yaml"), "version: 2\n")
		}, []string{e + "expect_invalid" + file}},
	} {
		t.Run(name, func(t *testing.T) {
			root := lintRepo(t, c.tc)
			if c.setup != nil {
				c.setup(t, root)
			}
			want := c.want
			if want == nil {
				want = []string{}
			}
			if got := lint(t, root); !slices.Equal(got, want) {
				t.Errorf("problems = %q, want %q", got, want)
			}
		})
	}
}

func TestLintExample(t *testing.T) {
	want := []string{"warning gaps demo-order.yaml"}
	if got := lint(t, "testdata/repo"); !slices.Equal(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
}

func TestLintNoRoot(t *testing.T) {
	if _, err := Lint(filepath.Join(t.TempDir(), "none"), nil); err == nil {
		t.Error("없는 root가 통과함")
	}
}
