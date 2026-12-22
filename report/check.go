package report

const (
	codeRunError        = "run_error"
	codeNoTests         = "no_tests"
	codeSkipped         = "skipped"
	codeExpectedFailure = "expected_failure"
	codeNoTC            = "no_tc"
	codeDuplicateTC     = "duplicate_tc"
	codeRetried         = "retried"
)

// Problem은 실행 결과를 그대로 믿을 수 없는 이유다.
type Problem struct {
	Code   string `json:"code"`
	TC     string `json:"tc,omitempty"`
	Detail string `json:"detail"`
}

// Check는 실행의 문제를 모두 돌려준다. 실패한 테스트는 문제가 아니라 판정의 대상이다.
func Check(r Report) []Problem {
	problems := []Problem{}
	for _, e := range r.Errors {
		problems = append(problems, Problem{Code: codeRunError, Detail: e})
	}
	if len(r.Tests) == 0 {
		problems = append(problems, Problem{Code: codeNoTests, Detail: "테스트가 0개"})
	}
	seen := map[string]bool{}
	for _, t := range r.Tests {
		if t.Status == "skipped" {
			problems = append(problems, Problem{codeSkipped, t.TC, t.name()})
		}
		switch {
		case t.TC == "":
			problems = append(problems, Problem{Code: codeNoTC, Detail: t.name()})
		case seen[t.TC]:
			problems = append(problems, Problem{codeDuplicateTC, t.TC, t.name()})
		}
		seen[t.TC] = true
	}
	return append(problems, r.found...)
}
