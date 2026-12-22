package testcase

import (
	"errors"
	"slices"

	"go.yaml.in/yaml/v4"
)

type outStep struct {
	Text  string `yaml:"text"`
	Quote string `yaml:"quote,omitempty"`
}

type outGap struct {
	Kind     string `yaml:"kind"`
	Quote    string `yaml:"quote,omitempty"`
	Question string `yaml:"question"`
}

type outCase struct {
	Version  int      `yaml:"version"`
	ID       string   `yaml:"id"`
	Title    string   `yaml:"title"`
	Audience Audience `yaml:"audience"`
	Status   Status   `yaml:"status"`
	Source   struct {
		Doc     string `yaml:"doc"`
		Section string `yaml:"section,omitempty"`
	} `yaml:"source"`
	Steps  []outStep `yaml:"steps,omitempty"`
	Expect string    `yaml:"expect,omitempty"`
	Gaps   []outGap  `yaml:"gaps,omitempty"`
}

// Marshal은 c를 TC 파일로 만든다. 만든 결과를 다시 읽어 c와 같은지 확인한다(Digest는 빼고 본다).
// Load가 거부하는 값이면 오류다.
func Marshal(c Case) ([]byte, error) {
	out := outCase{
		Version: 1, ID: c.ID, Title: c.Title, Audience: c.Audience, Status: c.Status, Expect: c.Expect,
	}
	out.Source.Doc, out.Source.Section = c.Source.Doc, c.Source.Section
	for _, s := range c.Steps {
		out.Steps = append(out.Steps, outStep(s))
	}
	for _, g := range c.Gaps {
		out.Gaps = append(out.Gaps, outGap(g))
	}
	data, err := yaml.Dump(out)
	if err != nil {
		return nil, err
	}
	got, err := parse(data, c.ID)
	if err != nil {
		return nil, err
	}
	if got.ID != c.ID || got.Title != c.Title || got.Audience != c.Audience || got.Status != c.Status ||
		got.Source != c.Source || got.Expect != c.Expect ||
		!slices.Equal(got.Steps, c.Steps) || !slices.Equal(got.Gaps, c.Gaps) {
		return nil, errors.New("만든 TC 파일을 다시 읽은 값이 다름: " + c.ID)
	}
	return data, nil
}
