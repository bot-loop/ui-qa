package guard

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"strings"
)

const (
	codeExpectationChanged = "expectation_changed"
	codeFileRemoved        = "file_removed"
	codeConfigChanged      = "config_changed"
	codeHelperChanged      = "helper_changed"
	codeAssertionChanged   = "assertion_changed"
	codeSoftAssertion      = "soft_assertion"
	codeDisabledTest       = "disabled_test"
	codeExpectBinding      = "expect_binding"
	codeAssertionSelector  = "assertion_selector"
	codeUnreadable         = "unreadable"
	codeActionSelector     = "action_selector"
	codeAdded              = "added"
	codeOther              = "other"
	codeOutsideRepair      = "outside_repair"
	codeCaseApproved       = "case_approved"
	codeCaseDraft          = "case_draft"
)

// Finding은 규칙 하나에 걸린 자리다. Before와 After는 PR에서 온 문구다.
type Finding struct {
	Code   string `json:"code"`
	Path   string `json:"path"`
	Line   int    `json:"line"` // head의 줄. 지워진 것은 base의 줄
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// Report는 검사 결과다. 세 배열은 비어도 nil이 아니다.
type Report struct {
	Violations []Finding `json:"violations"`
	Selectors  []Finding `json:"selectors"` // action_selector
	Review     []Finding `json:"review"`    // added, other, case_draft
}

func newReport() Report {
	return Report{Violations: []Finding{}, Selectors: []Finding{}, Review: []Finding{}}
}

// changedPaths는 앞뒤에서 내용이 다르거나 한쪽에만 있는 경로를 정렬해 돌려준다.
func changedPaths(base, head Files) []string {
	all := map[string]bool{}
	for _, files := range []Files{base, head} {
		for name := range files {
			b, inBase := base[name]
			h, inHead := head[name]
			if inBase != inHead || !bytes.Equal(b, h) {
				all[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(all))
}

// Check는 PR 검사다. 보호 경로의 변경만 본다.
func Check(ctx context.Context, base, head Files) (Report, error) {
	report := newReport()
	for _, name := range changedPaths(base, head) {
		if !protected(name) {
			continue
		}
		before, inBase := base[name]
		after, inHead := head[name]
		file := func(code string) {
			report.Violations = append(report.Violations, Finding{Code: code, Path: name, Line: 1})
		}
		var err error
		switch {
		case strings.HasPrefix(name, expectDir):
			file(codeExpectationChanged)
		case !inHead:
			file(codeFileRemoved)
		case name == configFile:
			file(codeConfigChanged)
		case inBase && !strings.HasSuffix(name, ".spec.ts"):
			file(codeHelperChanged)
		case !isScript(name):
			report.Review = append(report.Review, Finding{Code: codeAdded, Path: name, Line: 1})
		default:
			err = compare(ctx, name, before, after, !inBase, &report)
		}
		if err != nil {
			return Report{}, err
		}
	}
	return report, nil
}
