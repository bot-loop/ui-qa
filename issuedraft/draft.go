// Package issuedraft는 실패한 TC 하나의 저장된 실행 자료로 create_issue 초안을 만든다.
// 계약은 docs/design/v0.2.md의 #19 절.
package issuedraft

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/runner"
	"github.com/bot-loop/ui-qa/testcase"
	"github.com/bot-loop/ui-qa/triage"
)

// Attachment는 초안에 붙는 파일의 이름, 해시, 크기다.
type Attachment struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

// Params는 create_issue의 파라미터다.
type Params struct {
	Tracker   string `json:"tracker"`
	Container string `json:"container"`
	Title     string `json:"title"`
	Body      string `json:"body"` // 첨부 이름
	DedupeKey string `json:"dedupe_key"`
	Evidence  string `json:"evidence,omitempty"`
}

// Draft는 게시하기 전의 이슈 초안이다.
type Draft struct {
	Version       int          `json:"version"`        // 1
	Action        string       `json:"action"`         // create_issue
	ActionVersion string       `json:"action_version"` // 정의 파일 sha256의 앞 16자
	Params        Params       `json:"params"`
	Attachments   []Attachment `json:"attachments"`
	Missing       []string     `json:"missing"` // situation, evidence
	Content       []byte       `json:"-"`       // body.md
}

// Input은 초안 하나의 입력이다.
type Input struct {
	Selection  runner.Selection
	Result     judge.Result
	Failure    *triage.Failure // 분류하지 않았으면 nil
	Case       testcase.Case
	Playwright string   // 보고서의 버전
	File       string   // testDir 기준 spec 파일
	Files      []string // manifest.json의 파일 이름
	Codeowners []byte

	Container, EvidenceURL, TraceURL, EvidenceRef, Situation string
}

// ActionVersion은 testdata/create_issue.yaml의 해시다.
const ActionVersion = "6aa4853a8d67f1db"

const (
	bodyName      = "body.md"
	maxTitleRunes = 120
	maxSituation  = 8 << 10
)

// maxBytes는 create_issue 정의의 파라미터별 바이트 상한이다.
var maxBytes = map[string]int{"container": 200, "title": 480, "body": 65536, "dedupe_key": 128}

var (
	ErrInput      = errors.New("초안을 만들 수 없는 입력") // 종료 코드 2
	ErrSensitive  = errors.New("초안에 넣을 수 없는 값")  // 3
	ErrIncomplete = errors.New("사람이 채울 것이 남음")
)

// Publisher는 create_issue를 제안한다. 실제 구현은 bot-guard#7과 온톨로지 제안 API 뒤에 만든다.
type Publisher interface {
	Propose(ctx context.Context, d Draft) (proposalID string, err error)
}

// Submit은 Missing이 있으면 Publisher를 부르지 않고 ErrIncomplete를 돌려준다.
func Submit(ctx context.Context, p Publisher, d Draft) (string, error) {
	if len(d.Missing) > 0 {
		return "", fmt.Errorf("%w: %s", ErrIncomplete, strings.Join(d.Missing, ", "))
	}
	return p.Propose(ctx, d)
}

// 오류 문구에는 입력값을 넣지 않는다. 링크와 상황 글에는 비밀값이 있을 수 있다.
func inputError(reason string) error { return fmt.Errorf("%w: %s", ErrInput, reason) }

var containerPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// 두 값은 사람이 복사해 실행할 명령에 따옴표 없이 들어간다.
var (
	// commitPattern은 git rev-parse HEAD가 내는 SHA-1이나 SHA-256 해시 전체다.
	commitPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	// filePattern은 폴더와 파일 이름이 .이나 -로 시작하지 않아 상위 폴더로 나가지 못한다.
	filePattern = regexp.MustCompile(`^(?:[A-Za-z0-9_][A-Za-z0-9._-]*/)*[A-Za-z0-9_][A-Za-z0-9._-]*\.spec\.ts$`)
)

func check(in Input) error {
	switch {
	case in.Selection.Mode != runner.ModeApproved:
		return inputError("approved 실행이 아님")
	case in.Result.Verdict != judge.Fail:
		return inputError("판정이 fail이 아님")
	case len(in.Result.Reasons) == 0:
		return inputError("판정 이유가 없음")
	case in.Result.TC != in.Case.ID:
		return inputError("판정 결과와 TC 파일의 id가 다름")
	case !slices.ContainsFunc(in.Selection.TCs, func(s runner.Selected) bool {
		return s.ID == in.Case.ID && s.CaseDigest == in.Case.Digest
	}):
		return inputError("실행한 뒤 TC 파일이 바뀌었거나 실행에서 고르지 않은 TC")
	case in.Selection.Environment.Commit != "" && !commitPattern.MatchString(in.Selection.Environment.Commit):
		return inputError("실행 자료의 commit이 해시 형식이 아님")
	case !filePattern.MatchString(in.File):
		return inputError("실행 자료의 file이 e2e/tests 아래 .spec.ts 경로가 아님")
	case !containerPattern.MatchString(in.Container) || len(in.Container) > maxBytes["container"]:
		return inputError("container는 소유자/저장소 형식")
	case strings.ContainsFunc(in.EvidenceRef, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return inputError("evidence-ref에 공백이나 제어 문자가 있음")
	case len(in.Situation) > maxSituation || !utf8.ValidString(in.Situation):
		return inputError("상황 글은 8KiB까지의 UTF-8")
	}
	if err := checkEvidenceURL(in.EvidenceURL); err != nil {
		return err
	}
	if in.TraceURL == "" {
		return nil
	}
	return checkTraceURL(in.TraceURL)
}

// link는 https 링크를 읽는다. 사용자 정보, 질의 문자열, #은 서명된 토큰이 남을 수 있어 거부한다.
func link(raw string) (*url.URL, error) {
	if strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("<>\"`\\", r)
	}) {
		return nil, inputError("링크에 쓸 수 없는 문자가 있음")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return nil, inputError("링크는 https 주소")
	}
	if u.User != nil || strings.ContainsAny(raw, "?#") {
		return nil, inputError("링크에 사용자 정보, 질의 문자열, #을 넣지 않음")
	}
	return u, nil
}

var artifactPath = regexp.MustCompile(`^/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/actions/runs/[0-9]+/artifacts/[0-9]+$`)

func checkEvidenceURL(raw string) error {
	u, err := link(raw)
	if err != nil {
		return err
	}
	if u.Host != "github.com" || !artifactPath.MatchString(u.Path) {
		return inputError("evidence-url은 GitHub Actions artifact 링크")
	}
	return nil
}

// topLabel이 글자로 시작해야 하므로 127.1 같은 줄인 IP 표기도 걸린다.
var topLabel = regexp.MustCompile(`\.[a-z][a-z0-9-]*$`)

func checkTraceURL(raw string) error {
	u, err := link(raw)
	if err != nil {
		return err
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if net.ParseIP(host) != nil || !topLabel.MatchString(host) || strings.HasSuffix(host, ".localhost") {
		return inputError("trace-url의 호스트는 IP 주소와 localhost가 아닌 도메인")
	}
	return nil
}

func title(c testcase.Case) string {
	const prefix, suffix = "[화면 QA] ", " 실패 조사"
	id := "(" + c.ID + ")"
	name := []rune(c.Title)
	if room := maxTitleRunes - utf8.RuneCountInString(prefix+id+suffix); len(name) > room {
		name = name[:room]
	}
	return prefix + string(name) + id + suffix
}

// Build는 파일을 읽지 않는다. 입력이 대상이 아니면 ErrInput, 넣을 수 없는 값이 있으면 ErrSensitive다.
func Build(in Input) (Draft, error) {
	if err := check(in); err != nil {
		return Draft{}, err
	}
	content := []byte(body(in))
	d := Draft{
		Version: 1, Action: "create_issue", ActionVersion: ActionVersion,
		Params: Params{
			Tracker: "github", Container: in.Container, Title: title(in.Case), Body: bodyName,
			DedupeKey: "ui-qa:" + in.Case.ID + ":" + in.Result.Reasons[0].Code, Evidence: in.EvidenceRef,
		},
		Missing: []string{}, Content: content,
	}
	// 본문의 trace 링크는 인코딩돼 있어 원래 주소를 따로 본다.
	if found := Scan(strings.Join([]string{d.Params.Title, string(content), in.TraceURL, in.EvidenceRef}, "\n")); len(found) > 0 {
		return Draft{}, fmt.Errorf("%w: %s", ErrSensitive, strings.Join(found, ", "))
	}
	for name, size := range map[string]int{
		"title": len(d.Params.Title), "dedupe_key": len(d.Params.DedupeKey), "body": len(content),
	} {
		if size > maxBytes[name] {
			return Draft{}, fmt.Errorf("%s가 %d바이트를 넘음", name, maxBytes[name])
		}
	}
	sum := sha256.Sum256(content)
	d.Attachments = []Attachment{{Name: bodyName, SHA256: hex.EncodeToString(sum[:]), Size: len(content)}}
	if strings.TrimSpace(in.Situation) == "" {
		d.Missing = append(d.Missing, "situation")
	}
	if in.EvidenceRef == "" {
		d.Missing = append(d.Missing, "evidence")
	}
	return d, nil
}
