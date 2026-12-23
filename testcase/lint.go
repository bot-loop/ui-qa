package testcase

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bot-loop/ui-qa/judge"
)

// Level은 문제의 수준이다. error가 있으면 TC를 실행하지 않는다.
type Level string

const (
	Error   Level = "error"
	Warning Level = "warning"
)

const (
	codeInvalid         = "invalid"
	codeUnexpectedFile  = "unexpected_file"
	codeReservedID      = "reserved_id"
	codeSourceMissing   = "source_missing"
	codeSectionMissing  = "section_missing"
	codeExpectMissing   = "expect_missing"
	codeExpectInvalid   = "expect_invalid"
	codeApprovedGaps    = "approved_gaps"
	codeApprovedNoSteps = "approved_no_steps"
	codeGaps            = "gaps"
	codeQuoteMissing    = "quote_missing"
)

// Problem은 TC 파일의 문제 하나다. File은 TC 폴더 안의 파일 이름이다.
type Problem struct {
	Level              Level
	Code, File, Detail string
}

// Lint는 root 기준으로 출처 문서와 기대값 파일까지 확인한다.
func Lint(root string, cases []Case) ([]Problem, error) {
	// os.Root는 ".."와 링크로 root를 벗어나는 경로를 거부한다.
	repo, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = repo.Close() }()

	var problems []Problem
	for _, c := range cases {
		add := func(level Level, code, detail string) {
			problems = append(problems, Problem{level, code, c.ID + ".yaml", detail})
		}

		doc, err := readDoc(repo, c.Source.Doc)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			add(Error, codeSourceMissing, "출처 문서가 없음: "+c.Source.Doc)
		case err != nil:
			add(Error, codeInvalid, "source.doc은 저장소 안의 일반 파일이어야 함: "+err.Error())
		default:
			if c.Source.Section != "" && !HasSection(doc, c.Source.Section) {
				add(Error, codeSectionMissing, "출처 문서에 제목이 없음: "+c.Source.Section)
			}
			text := squash(doc)
			for _, quote := range quotes(c) {
				if !strings.Contains(text, squash(quote)) {
					add(Warning, codeQuoteMissing, "출처 문서에 없는 인용: "+quote)
				}
			}
		}

		if c.Audience == Agent {
			_, err := judge.LoadExpectation(filepath.Join(root, filepath.FromSlash(c.Expect)))
			switch {
			case errors.Is(err, fs.ErrNotExist):
				if c.Status == Approved {
					add(Error, codeExpectMissing, "승인된 TC의 기대값 파일이 없음: "+c.Expect)
				}
			case err != nil:
				add(Error, codeExpectInvalid, err.Error())
			}
		}

		switch {
		case c.Status == Approved:
			if len(c.Gaps) > 0 {
				add(Error, codeApprovedGaps, fmt.Sprintf("승인된 TC에 gaps %d개가 남음", len(c.Gaps)))
			}
			if len(c.Steps) == 0 {
				add(Error, codeApprovedNoSteps, "승인된 TC에 단계가 없음")
			}
		case len(c.Gaps) > 0:
			add(Warning, codeGaps, fmt.Sprintf("정해야 할 gaps %d개", len(c.Gaps)))
		}
	}
	return problems, nil
}

// readDoc은 저장소 안의 일반 파일을 읽는다. 마지막 경로가 링크면 거부한다.
func readDoc(repo *os.Root, name string) (string, error) {
	info, err := repo.Lstat(filepath.FromSlash(name))
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("일반 파일이 아님: " + name)
	}
	f, err := repo.Open(filepath.FromSlash(name))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	return string(data), err
}

// HasSection은 doc에 section과 같은 제목이 있는지 본다. Lint와 초안 생성이 함께 쓴다.
func HasSection(doc, section string) bool { return slices.Contains(headings(doc), section) }

var heading = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*)$`)

// headings는 문서의 제목 글을 돌려준다. 코드 블록 안의 '#' 줄은 제목이 아니다.
func headings(doc string) []string {
	var out []string
	fence := ""
	for _, l := range strings.Split(doc, "\n") {
		l = strings.TrimRight(l, "\r")
		mark := strings.TrimLeft(l, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(mark, fence) {
				fence = ""
			}
		case strings.HasPrefix(mark, "```"), strings.HasPrefix(mark, "~~~"):
			fence = mark[:3]
		default:
			if m := heading.FindStringSubmatch(l); m != nil {
				out = append(out, strings.TrimSpace(m[1]))
			}
		}
	}
	return out
}

// squash는 이어진 공백과 줄바꿈을 하나로 줄인다.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// quotes는 TC가 적은 문서 문구를 모은다.
func quotes(c Case) []string {
	var out []string
	for _, s := range c.Steps {
		if s.Quote != "" {
			out = append(out, s.Quote)
		}
	}
	for _, g := range c.Gaps {
		if g.Quote != "" {
			out = append(out, g.Quote)
		}
	}
	return out
}
