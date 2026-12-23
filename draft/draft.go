// Package draft는 기획 문서에서 TC 초안을 만든다. 모델 응답은 규칙 코드의 검사를 거친 것만 TC가 된다.
// 계약은 docs/design/v0.2.md의 #10 절.
package draft

import (
	"context"
	"crypto/sha256"
	_ "embed" // prompt.md
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/bot-loop/ui-qa/demo"
	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/testcase"
)

const (
	// MaxDocument는 기획 문서의 크기 상한이다.
	MaxDocument     = 64 << 10
	maxOutputTokens = 8192
)

//go:embed prompt.md
var prompt string

// Model은 모델을 한 번 부른다. 도구를 넘기지 않는다.
type Model interface {
	Generate(ctx context.Context, req Request) (Response, error)
}

// Request는 모델 입력이다.
type Request struct {
	System          string `json:"system"`
	User            string `json:"user"`
	MaxOutputTokens int    `json:"max_output_tokens"`
	PromptVersion   string `json:"prompt_version"`
}

// Response는 모델 출력과 사용량이다.
type Response struct {
	Text          string `json:"text"`
	Provider      string `json:"provider"`
	RequestModel  string `json:"request_model"`
	ResponseModel string `json:"response_model"`
	InputTokens   int64  `json:"input_tokens"`
	OutputTokens  int64  `json:"output_tokens"`
	Truncated     bool   `json:"truncated"`
}

// Recorded는 응답 파일을 돌려주는 Model이다. 명령의 --response가 쓴다.
type Recorded struct{ Path string }

// Generate는 Path의 JSON을 Response로 읽는다. 읽지 못하면 ErrResponse다.
func (r Recorded) Generate(context.Context, Request) (Response, error) {
	data, err := os.ReadFile(r.Path)
	if err != nil {
		return Response{}, fmt.Errorf("%w: %w", ErrResponse, err)
	}
	var res Response
	if err := decodeStrict(data, &res); err != nil {
		return Response{}, fmt.Errorf("%w: 응답 파일: %w", ErrResponse, err)
	}
	return res, nil
}

// Route는 앱이 받는 메서드와 경로다.
type Route struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// App은 모델과 규칙 코드가 쓰는 앱의 사실이다.
type App struct {
	Routes []Route           `json:"routes"`
	Pages  map[string]string `json:"pages"` // 경로 → HTML
}

// DemoApp은 데모 상점의 요청 목록과 화면을 읽는다.
func DemoApp() (App, error) {
	pages, err := demo.Pages()
	if err != nil {
		return App{}, err
	}
	app := App{Pages: map[string]string{}}
	for _, r := range demo.Routes() {
		app.Routes = append(app.Routes, Route{r.Method, r.Path})
	}
	for path, html := range pages {
		app.Pages[path] = string(html)
	}
	return app, nil
}

// Spec은 기획 문서 하나다.
type Spec struct {
	Path, Text string
	Taken      []string // TC 폴더에 이미 있는 id
}

// Name은 specs/<name>.md의 name이다. 형식이 다르면 false다.
func (s Spec) Name() (string, bool) {
	name, inSpecs := strings.CutPrefix(s.Path, "specs/")
	name, isDoc := strings.CutSuffix(name, ".md")
	return name, inSpecs && isDoc && judge.ValidID(name)
}

// Result는 검사를 통과한 초안이다.
type Result struct {
	Cases   []testcase.Case
	Moved   int // 단계에서 gaps로 옮긴 수
	Dropped int // gap의 인용과 겹쳐 지운 단계 수
}

// ErrResponse는 모델 응답을 TC로 만들 수 없다는 뜻이다.
var ErrResponse = errors.New("모델 응답을 쓸 수 없음")

// NewRequest는 문서의 형식과 크기를 확인하고 모델 입력을 만든다.
// 문서는 JSON 문자열 하나로 넣어 지시문과 섞이지 않게 한다.
func NewRequest(s Spec, app App) (Request, error) {
	switch _, ok := s.Name(); {
	case !ok:
		return Request{}, fmt.Errorf("문서 경로는 specs/<name>.md이고 name은 TC id 형식이어야 함: %q", s.Path)
	case len(s.Text) > MaxDocument:
		return Request{}, fmt.Errorf("문서가 %d바이트를 넘음", MaxDocument)
	case !utf8.ValidString(s.Text):
		return Request{}, errors.New("문서가 UTF-8이 아님")
	}
	user, err := json.Marshal(struct {
		Document string `json:"document"`
		App      App    `json:"app"`
	}{s.Text, app})
	if err != nil {
		return Request{}, err
	}
	sum := sha256.Sum256([]byte(prompt))
	return Request{
		System: prompt, User: string(user), MaxOutputTokens: maxOutputTokens,
		PromptVersion: hex.EncodeToString(sum[:])[:12],
	}, nil
}

// Generate는 모델을 한 번 부르고 응답을 검사한다. 재시도하지 않는다.
// 응답을 거부해도 받은 Response는 돌려준다.
func Generate(ctx context.Context, m Model, s Spec, app App) (Result, Response, error) {
	req, err := NewRequest(s, app)
	if err != nil {
		return Result{}, Response{}, err
	}
	res, err := m.Generate(ctx, req)
	if err != nil {
		return Result{}, Response{}, err
	}
	result, err := check(res, s, app)
	if err != nil {
		return Result{}, res, fmt.Errorf("%w: %w", ErrResponse, err)
	}
	return result, res, nil
}
