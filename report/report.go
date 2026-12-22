// Package report는 Playwright JSON 보고서를 읽고 판정의 입력으로 쓸 수 없는 실행을 찾는다.
// 계약은 docs/design/v0.1.md의 #5 절.
package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Attachment는 결과에 붙은 파일이나 본문이다.
type Attachment struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Path        string `json:"path"`
	Body        []byte `json:"body"` // JSON에 base64로 든 첨부. Path가 있으면 nil
}

// Test는 테스트 하나의 결과다.
type Test struct {
	TC          string   // tc 주석이 하나가 아니면 ""
	Title, File string   // File은 testDir 기준
	Suites      []string // describe 제목. 바깥부터이고 파일 이름은 없다
	Status      string   // passed, failed, timedOut, skipped, interrupted
	Retry       int
	StartedAt   time.Time
	Duration    time.Duration
	Attachments []Attachment
	// Errors는 결과의 오류마다 색 코드를 지운 첫 줄이다. 메시지의 나머지에는 테스트 소스와 로컬 경로가 있다.
	Errors []string
}

// Report는 보고서에서 판정에 쓰는 부분이다.
type Report struct {
	Version   string // Playwright 버전
	ServerURL string // config.webServer.url
	Errors    []string
	Tests     []Test

	// found는 Test에 남지 않는 값(expectedStatus, 결과 수)에서 Load가 찾은 문제다.
	// Report를 그대로 넘겨받는 쪽의 Check에도 나오게 안에 둔다.
	found []Problem
}

type jsonReport struct {
	Config *struct {
		Version   string `json:"version"`
		WebServer *struct {
			URL string `json:"url"`
		} `json:"webServer"`
	} `json:"config"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
	Suites []jsonSuite `json:"suites"`
}

type jsonSuite struct {
	Title  string      `json:"title"`
	Specs  []jsonSpec  `json:"specs"`
	Suites []jsonSuite `json:"suites"`
}

type jsonSpec struct {
	Title string `json:"title"`
	File  string `json:"file"`
	Tests []struct {
		ExpectedStatus string `json:"expectedStatus"`
		Annotations    []struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"annotations"`
		Results []struct {
			Status      string       `json:"status"`
			Retry       int          `json:"retry"`
			StartTime   time.Time    `json:"startTime"`
			Duration    float64      `json:"duration"` // 밀리초
			Attachments []Attachment `json:"attachments"`
			Errors      []struct {
				Message string `json:"message"`
			} `json:"errors"`
		} `json:"results"`
	} `json:"tests"`
}

// Load는 보고서를 읽고 Check의 결과를 함께 돌려준다. 해석하지 못하면 오류다.
func Load(path string) (Report, []Problem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Report{}, nil, err
	}
	var raw jsonReport
	if err := json.Unmarshal(data, &raw); err != nil {
		return Report{}, nil, fmt.Errorf("보고서를 해석하지 못함: %w", err)
	}
	if raw.Config == nil || raw.Config.Version == "" {
		return Report{}, nil, errors.New("config.version이 없어 Playwright 보고서가 아님")
	}
	r := Report{Version: raw.Config.Version}
	if raw.Config.WebServer != nil {
		r.ServerURL = raw.Config.WebServer.URL
	}
	for _, e := range raw.Errors {
		r.Errors = append(r.Errors, e.Message)
	}
	// 최상위 suite는 파일이라 그 제목은 describe 제목이 아니다.
	for _, s := range raw.Suites {
		r.add(s, nil)
	}
	return r, Check(r), nil
}

func (r *Report) add(suite jsonSuite, describes []string) {
	for _, spec := range suite.Specs {
		for _, t := range spec.Tests {
			test := Test{Title: spec.Title, File: spec.File, Suites: describes}
			var ids []string
			for _, a := range t.Annotations {
				if a.Type == "tc" {
					ids = append(ids, a.Description)
				}
			}
			if len(ids) == 1 {
				test.TC = ids[0]
			}
			if n := len(t.Results); n > 0 {
				last := t.Results[n-1]
				test.Status = last.Status
				test.Retry = last.Retry
				test.StartedAt = last.StartTime
				test.Duration = time.Duration(last.Duration * float64(time.Millisecond))
				test.Attachments = last.Attachments
				for _, e := range last.Errors {
					test.Errors = append(test.Errors, firstLine(e.Message))
				}
			}
			if t.ExpectedStatus != "passed" && test.Status != "skipped" {
				r.found = append(r.found, Problem{codeExpectedFailure, test.TC, test.name() + ": expectedStatus=" + t.ExpectedStatus})
			}
			if len(t.Results) != 1 {
				r.found = append(r.found, Problem{codeRetried, test.TC, fmt.Sprintf("%s: 결과 %d개", test.name(), len(t.Results))})
			}
			r.Tests = append(r.Tests, test)
		}
	}
	for _, s := range suite.Suites {
		// Clip으로 형제 suite가 같은 배열에 덧쓰지 않게 한다.
		r.add(s, append(slices.Clip(describes), s.Title))
	}
}

var colorCode = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func firstLine(message string) string {
	line, _, _ := strings.Cut(colorCode.ReplaceAllString(message, ""), "\n")
	return line
}

func (t Test) name() string { return t.File + " " + t.Title }
