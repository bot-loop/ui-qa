package issuedraft

import (
	"slices"
	"strings"
)

// owner는 CODEOWNERS에서 path에 맞는 마지막 줄의 담당을 @ 없이 돌려준다.
// /로 시작하는 폴더와 파일 줄만 읽고, 다른 모양의 줄이 하나라도 있으면 정하지 않는다.
func owner(codeowners []byte, path string) []string {
	var owners []string
	for line := range strings.SplitSeq(string(codeowners), "\n") {
		fields := strings.Fields(line)
		if i := slices.IndexFunc(fields, func(f string) bool { return strings.HasPrefix(f, "#") }); i >= 0 {
			fields = fields[:i]
		}
		if len(fields) == 0 {
			continue
		}
		pattern := fields[0]
		if !strings.HasPrefix(pattern, "/") || strings.ContainsAny(pattern, `*?[\`) {
			return nil
		}
		dir := strings.TrimSuffix(pattern, "/") + "/"
		if !strings.HasPrefix(path, dir) && path != pattern {
			continue
		}
		owners = nil
		for _, f := range fields[1:] {
			// 이메일 담당은 본문에 넣지 않는다.
			name, ok := strings.CutPrefix(f, "@")
			if !ok {
				owners = nil
				break
			}
			owners = append(owners, name)
		}
	}
	return owners
}
