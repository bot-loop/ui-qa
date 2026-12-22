package testcase

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMarshal(t *testing.T) {
	cases := map[string]Case{
		"full": {
			ID: "demo-order", Title: `따옴표 " 와: #기호`, Audience: Agent, Status: Draft,
			Source: Source{"specs/demo-shop.md", "주문"},
			Steps:  []Step{{"- 목록처럼 보이는 글", "null"}, {"true", ""}},
			Expect: "e2e/expect/demo-order.yaml",
			Gaps:   []Gap{{"conflict", "", "여러 줄\n---\nstatus: approved"}, {"undefined", " 앞뒤 공백 ", "123"}},
		},
		"human": {ID: "demo-look", Title: "123", Audience: Human, Status: Draft, Source: Source{Doc: "a.md"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			data, err := Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, c.ID+".yaml"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			got, problems, err := Load(dir)
			if err != nil || len(problems) != 0 || len(got) != 1 {
				t.Fatal(problems, err, string(data))
			}
			got[0].Digest = ""
			if !reflect.DeepEqual(got[0], c) {
				t.Errorf("다시 읽은 값 %+v\n%s", got[0], data)
			}
		})
	}
}

func TestMarshalRejects(t *testing.T) {
	base := Case{ID: "demo-look", Title: "제목", Audience: Human, Status: Draft, Source: Source{Doc: "a.md"}}
	for name, change := range map[string]func(*Case){
		"id":     func(c *Case) { c.ID = "../x" },
		"title":  func(c *Case) { c.Title = "" },
		"expect": func(c *Case) { c.Expect = "e2e/expect/demo-look.yaml" },
		"gap":    func(c *Case) { c.Gaps = []Gap{{Kind: "undefined"}} },
	} {
		c := base
		change(&c)
		if data, err := Marshal(c); err == nil {
			t.Errorf("%s: 통과함\n%s", name, data)
		}
	}
}
