package guard

import (
	"context"
	"strings"
)

// CheckRepair는 healer 결과 검사다. 기존 spec 파일의 행동 선택자 변경만 통과한다.
func CheckRepair(ctx context.Context, base, head Files) (Report, error) {
	report := newReport()
	for _, name := range changedPaths(base, head) {
		before, inBase := base[name]
		after, inHead := head[name]
		if !inBase || !inHead || !strings.HasPrefix(name, testsDir) || !strings.HasSuffix(name, ".spec.ts") {
			report.Violations = append(report.Violations, Finding{Code: codeOutsideRepair, Path: name, Line: 1})
			continue
		}
		if err := compare(ctx, name, before, after, false, &report); err != nil {
			return Report{}, err
		}
	}
	report.Violations = append(report.Violations, report.Review...)
	report.Review = []Finding{}
	return report, nil
}
