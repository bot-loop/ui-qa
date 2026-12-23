package triage

import (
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
	"github.com/bot-loop/ui-qa/runner"
)

// RunTC는 결과를 남기지 못한 실행의 실패에 쓰는 TC 자리다.
const RunTC = "_run"

const maxNote = 200

// Confirmed는 사람이 고친 triage/<주>.yaml의 내용이다.
type Confirmed struct {
	Week    Week
	Entries []Entry
}

// Entry는 확정 하나다.
type Entry struct {
	Run, TC string
	Cause   Cause
	Note    string
	Bug     string // 등록한 환경 버그의 id. 없으면 ""
}

type fileConfirmed struct {
	Version   *int   `yaml:"version"`
	Week      string `yaml:"week"`
	Confirmed []struct {
		Run   string `yaml:"run"`
		TC    string `yaml:"tc"`
		Cause Cause  `yaml:"cause"`
		Note  string `yaml:"note"`
		Bug   string `yaml:"bug"`
	} `yaml:"confirmed"`
}

// LoadConfirmed는 확정 파일 하나를 읽고 검사한다. 파일이 없으면 fs.ErrNotExist다.
func LoadConfirmed(path string) (Confirmed, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Confirmed{}, err
	}
	c, err := parseConfirmed(data, strings.TrimSuffix(filepath.Base(path), ".yaml"))
	if err != nil {
		return Confirmed{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func parseConfirmed(data []byte, name string) (Confirmed, error) {
	var f fileConfirmed
	// Load는 중복 키와 두 번째 문서를 기본으로 거부한다.
	if err := yaml.Load(data, &f, yaml.WithKnownFields()); err != nil {
		return Confirmed{}, err
	}
	if f.Version == nil || *f.Version != 1 {
		return Confirmed{}, errors.New("version은 1이어야 함")
	}
	if f.Week != name {
		return Confirmed{}, fmt.Errorf("week %q가 파일 이름 %q와 다름", f.Week, name)
	}
	week, err := ParseWeek(f.Week)
	if err != nil {
		return Confirmed{}, err
	}
	c := Confirmed{Week: week}
	seen := map[[2]string]bool{}
	for i, e := range f.Confirmed {
		key := [2]string{e.Run, e.TC}
		var problem string
		switch {
		case !runner.ValidRunID(e.Run):
			problem = "run이 실행 id 형식이 아님"
		case strings.HasSuffix(e.Run, "-r1"):
			problem = "다시 실행은 원래 실행의 행으로 확정함"
		case e.TC != RunTC && !judge.ValidID(e.TC):
			problem = "tc가 TC id나 _run이 아님"
		case e.Cause == Unclassified || !slices.Contains(Causes, e.Cause):
			problem = "cause는 product, automation, environment, flaky 가운데 하나"
		case strings.TrimSpace(e.Note) == "" || utf8.RuneCountInString(e.Note) > maxNote ||
			strings.ContainsFunc(e.Note, unicode.IsControl):
			problem = "note는 한 줄 1~200자"
		case e.Bug != "" && (e.Cause != Environment || !bugIDPattern.MatchString(e.Bug)):
			problem = "bug는 cause가 environment일 때만 쓰는 등록한 버그의 id"
		case seen[key]:
			problem = "같은 run과 tc가 반복됨"
		}
		if problem != "" {
			return Confirmed{}, fmt.Errorf("confirmed[%d]: %s", i, problem)
		}
		seen[key] = true
		c.Entries = append(c.Entries, Entry{e.Run, e.TC, e.Cause, e.Note, e.Bug})
	}
	return c, nil
}
