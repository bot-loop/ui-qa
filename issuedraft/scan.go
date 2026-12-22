package issuedraft

import "regexp"

// scanRules의 순서가 Scan 결과의 순서다.
var scanRules = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"local_path", regexp.MustCompile(`/Users/|/home/|/private/|/tmp/|/var/folders/|/root/|file://|\b[A-Za-z]:\\`)},
	// 접두어는 단어의 처음에서만 본다. risk-1 같은 id가 sk-로 걸리지 않는다.
	{"token", regexp.MustCompile(`(?:^|[^A-Za-z0-9])(?:ghp_|gho_|ghs_|ghu_|github_pat_|sk-|xox)[A-Za-z0-9_-]{16,}` +
		`|AKIA[0-9A-Z]{16}` +
		`|Bearer [A-Za-z0-9._~+/=-]{16,}` +
		`|-----BEGIN`)},
	{"email", regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)},
}

// Scan은 text에서 걸린 규칙의 이름을 돌려준다. 걸린 값은 돌려주지 않는다.
func Scan(text string) []string {
	var found []string
	for _, r := range scanRules {
		if r.pattern.MatchString(text) {
			found = append(found, r.name)
		}
	}
	return found
}
