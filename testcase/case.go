// Package testcase는 TC 파일(tc/<id>.yaml)을 읽고 검사한다.
// 계약은 docs/design/v0.2.md의 #9 절.
package testcase

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"github.com/bot-loop/ui-qa/judge"
)

// Audience는 TC를 실행하는 쪽이다.
type Audience string

// 사람용은 사용성과 시각 판단, 에이전트용은 자동 실행이다.
const (
	Human Audience = "human"
	Agent Audience = "agent"
)

// Status는 TC의 승인 상태다. approved는 사람만 쓴다.
type Status string

const (
	Draft    Status = "draft"
	Approved Status = "approved"
)

// Source는 TC의 출처 문서다.
type Source struct{ Doc, Section string }

// Step은 단계 하나다. Quote는 근거가 되는 문서 문구다.
type Step struct{ Text, Quote string }

// Gap은 문서에 정해지지 않았거나 앱과 다른 내용이다.
type Gap struct{ Kind, Quote, Question string }

// Case는 TC 파일 하나다.
type Case struct {
	ID, Title string
	Audience  Audience
	Status    Status
	Source    Source
	Steps     []Step
	Expect    string
	Gaps      []Gap
	Digest    string // 파일 sha256의 앞 16자
}

// SeedID는 seed 테스트의 id다. 실행 환경 확인용이고 TC가 아니다.
const SeedID = "demo-open"

const (
	maxTitle = 200
	maxText  = 300
	maxSteps = 50
)

type fileCase struct {
	Version  *int     `yaml:"version"`
	ID       string   `yaml:"id"`
	Title    string   `yaml:"title"`
	Audience Audience `yaml:"audience"`
	Status   Status   `yaml:"status"`
	Source   struct {
		Doc     string `yaml:"doc"`
		Section string `yaml:"section"`
	} `yaml:"source"`
	Steps []struct {
		Text  string `yaml:"text"`
		Quote string `yaml:"quote"`
	} `yaml:"steps"`
	// human은 expect 키 자체를 적지 않는다. 빈 값과 구분하려고 포인터로 읽는다.
	Expect *string `yaml:"expect"`
	Gaps   []struct {
		Kind     string `yaml:"kind"`
		Quote    string `yaml:"quote"`
		Question string `yaml:"question"`
	} `yaml:"gaps"`
}

// Load는 dir의 TC를 id 순으로 읽는다. 읽지 못한 파일은 Problem으로 돌려주고 Case에는 넣지 않는다.
// 폴더가 없으면 오류다.
func Load(dir string) ([]Case, []Problem, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("%s: 폴더가 아님", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var cases []Case
	var problems []Problem
	for _, entry := range entries {
		name := entry.Name()
		add := func(code, detail string) {
			problems = append(problems, Problem{Error, code, name, detail})
		}
		id, isYAML := strings.CutSuffix(name, ".yaml")
		switch {
		case !entry.Type().IsRegular() || !isYAML && name != "README.md":
			add(codeUnexpectedFile, "*.yaml과 README.md 파일만 둠")
		case name == "README.md":
		case id == SeedID:
			add(codeReservedID, SeedID+"은 seed 테스트의 id라 TC로 쓰지 못함")
		default:
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return nil, nil, err
			}
			c, err := parse(data, id)
			if err != nil {
				add(codeInvalid, err.Error())
				continue
			}
			cases = append(cases, c)
		}
	}
	slices.SortFunc(cases, func(a, b Case) int { return cmp.Compare(a.ID, b.ID) })
	return cases, problems, nil
}

// line은 제어 문자가 없는 1~max자의 한 줄인지 확인한다.
func line(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= max && !strings.ContainsFunc(s, func(r rune) bool {
		// U+2028, U+2029도 줄을 나눈다.
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	})
}

func parse(data []byte, id string) (Case, error) {
	var f fileCase
	// Load는 중복 키와 두 번째 문서를 기본으로 거부한다. 오류가 있으면 채워진 값을 쓰지 않는다.
	if err := yaml.Load(data, &f, yaml.WithKnownFields()); err != nil {
		return Case{}, err
	}
	switch {
	case f.Version == nil || *f.Version != 1:
		return Case{}, errors.New("version은 1이어야 함")
	case f.ID != id || !judge.ValidID(id):
		return Case{}, fmt.Errorf("id는 파일 이름 %q와 같고 TC id 형식이어야 함", id)
	case !line(f.Title, maxTitle):
		return Case{}, fmt.Errorf("title은 1~%d자의 한 줄이어야 함", maxTitle)
	case f.Audience != Human && f.Audience != Agent:
		return Case{}, errors.New("audience는 human이나 agent여야 함")
	case f.Status != Draft && f.Status != Approved:
		return Case{}, errors.New("status는 draft나 approved여야 함")
	case !strings.HasSuffix(f.Source.Doc, ".md"):
		return Case{}, errors.New("source.doc은 .md 경로여야 함")
	case len(f.Steps) > maxSteps:
		return Case{}, fmt.Errorf("steps는 %d개까지", maxSteps)
	case f.Audience == Human && f.Expect != nil:
		return Case{}, errors.New("human은 expect를 적지 않음")
	case f.Audience == Agent && (f.Expect == nil || *f.Expect != expectPath(id)):
		return Case{}, fmt.Errorf("agent의 expect는 %s여야 함", expectPath(id))
	}
	sum := sha256.Sum256(data)
	c := Case{
		ID: id, Title: f.Title, Audience: f.Audience, Status: f.Status,
		Source: Source{f.Source.Doc, f.Source.Section}, Digest: hex.EncodeToString(sum[:])[:16],
	}
	if f.Expect != nil {
		c.Expect = *f.Expect
	}
	for i, s := range f.Steps {
		if !line(s.Text, maxText) {
			return Case{}, fmt.Errorf("steps[%d].text는 1~%d자의 한 줄이어야 함", i, maxText)
		}
		c.Steps = append(c.Steps, Step{s.Text, s.Quote})
	}
	for i, g := range f.Gaps {
		if g.Kind != "undefined" && g.Kind != "conflict" || strings.TrimSpace(g.Question) == "" {
			return Case{}, fmt.Errorf("gaps[%d]는 kind가 undefined나 conflict이고 question이 있어야 함", i)
		}
		c.Gaps = append(c.Gaps, Gap{g.Kind, g.Quote, g.Question})
	}
	return c, nil
}

func expectPath(id string) string { return "e2e/expect/" + id + ".yaml" }
