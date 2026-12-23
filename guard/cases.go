package guard

import (
	"context"
	"path"
	"strings"

	"go.yaml.in/yaml/v4"
)

// TC 승인 보호의 계약은 docs/design/v0.2.md의 #9 절.

// LoadCases는 커밋의 tc/ 전체를 읽는다. 규칙은 LoadCommit과 같다.
func LoadCases(ctx context.Context, repoDir, commit string) (Files, error) {
	return loadTree(ctx, repoDir, commit, "tc")
}

// CheckCommits는 merge-base와 head의 e2e/, 루트 package.json, tc/를 검사한다.
func CheckCommits(ctx context.Context, repoDir, base, head string) (Report, error) {
	from, err := MergeBase(ctx, repoDir, base, head)
	if err != nil {
		return Report{}, err
	}
	before, err := loadTree(ctx, repoDir, from, "e2e", rootPackageFile)
	if err != nil {
		return Report{}, err
	}
	after, err := loadTree(ctx, repoDir, head, "e2e", rootPackageFile)
	if err != nil {
		return Report{}, err
	}
	report, err := Check(ctx, before, after)
	if err != nil {
		return Report{}, err
	}
	casesBefore, err := LoadCases(ctx, repoDir, from)
	if err != nil {
		return Report{}, err
	}
	casesAfter, err := LoadCases(ctx, repoDir, head)
	if err != nil {
		return Report{}, err
	}
	checkCases(casesBefore, casesAfter, &report)
	return report, nil
}

// checkCases는 승인된 TC의 추가, 수정, 삭제를 위반으로 report에 더한다.
func checkCases(base, head Files, report *Report) {
	for _, name := range changedPaths(base, head) {
		if name == casesDoc {
			continue
		}
		finding := func(code string) Finding { return Finding{Code: code, Path: name, Line: 1} }
		// 하위 폴더와 *.yaml이 아닌 파일은 TC로 읽지 못한다.
		readable := path.Dir(name)+"/" == casesDir && strings.HasSuffix(name, ".yaml")
		approved := false
		for _, side := range []Files{base, head} {
			data, ok := side[name]
			if !ok {
				continue
			}
			status, ok := caseStatus(data)
			readable = readable && ok
			approved = approved || status == "approved"
		}
		switch {
		case !readable:
			report.Violations = append(report.Violations, finding(codeUnreadable))
		case approved:
			report.Violations = append(report.Violations, finding(codeCaseApproved))
		default:
			report.Review = append(report.Review, finding(codeCaseDraft))
		}
	}
}

// caseStatus는 TC 파일의 status를 읽는다. draft와 approved만 받는다.
func caseStatus(data []byte) (string, bool) {
	var f struct {
		Status string `yaml:"status"`
	}
	// testcase와 같은 파서를 쓴다. Load는 중복 키와 두 번째 문서를 거부한다.
	if err := yaml.Load(data, &f); err != nil {
		return "", false
	}
	return f.Status, f.Status == "draft" || f.Status == "approved"
}
