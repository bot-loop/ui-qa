// Package judge는 서버 로그와 기대값을 대조해 TC마다 판정을 낸다.
// 계약은 docs/design/v0.1.md의 #6 절.
package judge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Event는 서버 로그에 있어야 하는 요청 하나다.
type Event struct {
	Method, Path string
	Status       int
	Event        string
}

// Screen은 기준 화면과 비교할 첨부 하나다.
type Screen struct {
	Name         string
	MaxDiffRatio float64
}

// Expectation은 사람이 정한 TC 하나의 기대값이다.
type Expectation struct {
	TC      string
	Ordered bool
	Events  []Event
	Screens []Screen
	Digest  string // 파일 sha256의 앞 16자
}

var (
	idPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	methodPattern = regexp.MustCompile(`^[A-Z]+$`)
	eventPattern  = regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)
)

// ValidID는 TC id와 화면 이름의 형식인지 확인한다. 둘은 파일 경로가 된다.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// 빠진 필드를 빈 값과 구분하려고 포인터로 읽는다.
type fileExpectation struct {
	Version *int    `yaml:"version"`
	TC      *string `yaml:"tc"`
	Ordered *bool   `yaml:"ordered"`
	Events  []struct {
		Method string `yaml:"method"`
		Path   string `yaml:"path"`
		Status int    `yaml:"status"`
		Event  string `yaml:"event"`
	} `yaml:"events"`
	Screens []struct {
		Name         string   `yaml:"name"`
		MaxDiffRatio *float64 `yaml:"max_diff_ratio"`
	} `yaml:"screens"`
}

// LoadExpectation은 <TC id>.yaml을 읽는다. 파일이 없으면 fs.ErrNotExist다.
func LoadExpectation(path string) (Expectation, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Expectation{}, err
	}
	e, err := parseExpectation(data, strings.TrimSuffix(filepath.Base(path), ".yaml"))
	if err != nil {
		return Expectation{}, fmt.Errorf("%s: %w", path, err)
	}
	return e, nil
}

func parseExpectation(data []byte, tc string) (Expectation, error) {
	var f fileExpectation
	// Load는 중복 키와 두 번째 문서를 기본으로 거부한다.
	if err := yaml.Load(data, &f, yaml.WithKnownFields()); err != nil {
		return Expectation{}, err
	}
	switch {
	case f.Version == nil || *f.Version != 1:
		return Expectation{}, errors.New("version은 1이어야 함")
	case f.TC == nil || *f.TC != tc || !ValidID(tc):
		return Expectation{}, fmt.Errorf("tc는 파일 이름 %q와 같고 TC id 형식이어야 함", tc)
	case f.Ordered == nil:
		return Expectation{}, errors.New("ordered가 없음")
	case len(f.Events) == 0:
		return Expectation{}, errors.New("events가 1개 이상 있어야 함")
	}
	sum := sha256.Sum256(data)
	e := Expectation{TC: tc, Ordered: *f.Ordered, Digest: hex.EncodeToString(sum[:])[:16]}
	for i, v := range f.Events {
		if !methodPattern.MatchString(v.Method) || !strings.HasPrefix(v.Path, "/") || strings.Contains(v.Path, "?") ||
			v.Status < 100 || v.Status > 599 || !eventPattern.MatchString(v.Event) {
			return Expectation{}, fmt.Errorf("events[%d]의 형식 오류: %+v", i, v)
		}
		e.Events = append(e.Events, Event{v.Method, v.Path, v.Status, v.Event})
	}
	seen := map[string]bool{}
	for i, v := range f.Screens {
		// NaN은 두 비교가 모두 거짓이므로 범위 안인지를 묻는다.
		if !ValidID(v.Name) || seen[v.Name] || v.MaxDiffRatio == nil || !(*v.MaxDiffRatio >= 0 && *v.MaxDiffRatio < 1) {
			return Expectation{}, fmt.Errorf("screens[%d]의 형식 오류: 이름은 겹치지 않는 TC id 형식, max_diff_ratio는 0 이상 1 미만", i)
		}
		seen[v.Name] = true
		e.Screens = append(e.Screens, Screen{v.Name, *v.MaxDiffRatio})
	}
	return e, nil
}
