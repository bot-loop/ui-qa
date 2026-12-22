package testcase

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const valid = `version: 1
id: demo-order
title: 주문한다
audience: agent
status: draft
source: {doc: specs/demo-shop.md}
steps:
  - text: 담는다
expect: e2e/expect/demo-order.yaml
`

// replace는 valid의 old를 new로 바꾼다.
func replace(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(valid, old) {
		t.Fatalf("%q가 없음", old)
	}
	return strings.Replace(valid, old, new, 1)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func codes(problems []Problem) []string {
	out := []string{}
	for _, p := range problems {
		out = append(out, string(p.Level)+" "+p.Code+" "+p.File)
	}
	return out
}

func TestLoadExample(t *testing.T) {
	cases, problems, err := Load("testdata/repo/tc")
	if err != nil || len(problems) != 0 || len(cases) != 1 {
		t.Fatalf("Load() = %+v, %+v, %v", cases, problems, err)
	}
	want := Case{
		ID: "demo-order", Title: "상품 하나를 담아 주문한다", Audience: Agent, Status: Draft,
		Source: Source{"specs/demo-shop.md", "주문"},
		Steps: []Step{
			{"상품 목록에서 연필을 담는다", "상품마다 담기 버튼이 있다"},
			{"받는 사람을 적고 주문을 제출한다", ""},
		},
		Expect: "e2e/expect/demo-order.yaml",
		Gaps:   []Gap{{"undefined", "많이 주문하면 제한한다", "제한하는 수량이 몇 개인지"}},
		Digest: cases[0].Digest,
	}
	if !reflect.DeepEqual(cases[0], want) || len(cases[0].Digest) != 16 {
		t.Errorf("case = %+v", cases[0])
	}
}

func TestLoad(t *testing.T) {
	human := replace(t, "audience: agent", "audience: human")
	human = strings.Replace(human, "expect: e2e/expect/demo-order.yaml\n", "", 1)
	step := "  - text: 담는다\n"
	for name, c := range map[string]struct {
		content string
		ok      bool
	}{
		"valid":          {valid, true},
		"human":          {human, true},
		"no_steps":       {replace(t, "steps:\n"+step, ""), true},
		"steps_50":       {replace(t, step, strings.Repeat(step, 50)), true},
		"title_200":      {replace(t, "주문한다", strings.Repeat("가", 200)), true},
		"text_300":       {replace(t, "담는다", strings.Repeat("가", 300)), true},
		"unknown_field":  {valid + "extra: 1\n", false},
		"duplicate_key":  {valid + "status: approved\n", false},
		"two_documents":  {valid + "---\n" + valid, false},
		"id_mismatch":    {replace(t, "id: demo-order", "id: demo-other"), false},
		"empty":          {"", false},
		"no_version":     {replace(t, "version: 1\n", ""), false},
		"version_2":      {replace(t, "version: 1", "version: 2"), false},
		"no_title":       {replace(t, "title: 주문한다\n", ""), false},
		"title_201":      {replace(t, "주문한다", strings.Repeat("가", 201)), false},
		"title_lines":    {replace(t, "title: 주문한다", `title: "a\nb"`), false},
		"title_control":  {replace(t, "title: 주문한다", `title: "a\x1bb"`), false},
		"bad_audience":   {replace(t, "audience: agent", "audience: bot"), false},
		"bad_status":     {replace(t, "status: draft", "status: done"), false},
		"doc_not_md":     {replace(t, "specs/demo-shop.md", "specs/demo-shop.txt"), false},
		"no_source":      {replace(t, "source: {doc: specs/demo-shop.md}\n", ""), false},
		"steps_51":       {replace(t, step, strings.Repeat(step, 51)), false},
		"text_301":       {replace(t, "담는다", strings.Repeat("가", 301)), false},
		"text_lines":     {replace(t, "text: 담는다", `text: "a\nb"`), false},
		"agent_no_exp":   {replace(t, "expect: e2e/expect/demo-order.yaml\n", ""), false},
		"other_expect":   {replace(t, "expect/demo-order.yaml", "expect/other.yaml"), false},
		"human_expect":   {replace(t, "audience: agent", "audience: human"), false},
		"gap_kind":       {valid + "gaps: [{kind: other, question: q}]\n", false},
		"gap_question":   {valid + "gaps: [{kind: conflict, question: ' '}]\n", false},
		"gap_extra":      {valid + "gaps: [{kind: conflict, question: q, x: 1}]\n", false},
		"step_extra_key": {replace(t, step, step+"    event: x\n"), false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "demo-order.yaml"), c.content)
			cases, problems, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{}
			count := 1
			if !c.ok {
				want, count = []string{"error invalid demo-order.yaml"}, 0
			}
			if len(cases) != count || !slices.Equal(codes(problems), want) {
				t.Errorf("Load() = %+v, %+v", cases, problems)
			}
		})
	}
}

func TestLoadOrder(t *testing.T) {
	dir := t.TempDir()
	// 파일 이름 순서("aa-b.yaml" < "aa.yaml")와 id 순서는 다르다.
	for _, id := range []string{"aa-b", "aa"} {
		write(t, filepath.Join(dir, id+".yaml"), strings.ReplaceAll(valid, "demo-order", id))
	}
	cases, problems, err := Load(dir)
	if err != nil || len(problems) != 0 || len(cases) != 2 || cases[0].ID != "aa" || cases[1].ID != "aa-b" {
		t.Errorf("Load() = %+v, %+v, %v", cases, problems, err)
	}
}

func TestLoadFolder(t *testing.T) {
	if _, _, err := Load(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("없는 폴더가 통과함")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "file"), "")
	if _, _, err := Load(filepath.Join(dir, "file")); err == nil {
		t.Error("파일을 폴더로 읽음")
	}
	if err := os.Symlink(dir, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(filepath.Join(dir, "link")); err == nil {
		t.Error("링크인 폴더를 읽음")
	}
}
