package issuedraft

import (
	"slices"
	"testing"
)

func TestScan(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"macos_home":   {"open /Users/someone/a", []string{"local_path"}},
		"linux_runner": {"/home/runner/work/a", []string{"local_path"}},
		"file_url":     {"file:///srv/a", []string{"local_path"}},
		"private":      {"/private/x", []string{"local_path"}},
		"tmp":          {"/tmp/x", []string{"local_path"}},
		"var_folders":  {"/var/folders/x", []string{"local_path"}},
		"root":         {"/root/x", []string{"local_path"}},
		"windows":      {`C:\work\a`, []string{"local_path"}},

		"github_token": {"token ghp_0123456789abcdef", []string{"token"}},
		"oauth_token":  {"gho_0123456789abcdef", []string{"token"}},
		"server_token": {"=ghs_0123456789abcdef", []string{"token"}},
		"user_token":   {"ghu_0123456789abcdef", []string{"token"}},
		"fine_grained": {"github_pat_0123456789abcdef", []string{"token"}},
		"sk":           {`"sk-0123456789abcdef"`, []string{"token"}},
		"slack":        {"xoxb-0123456789-abcdef", []string{"token"}},
		"aws":          {"AKIAABCDEFGHIJKLMNOP", []string{"token"}},
		"bearer":       {"Authorization: Bearer abcdefgh.ijklmnop", []string{"token"}},
		"private_key":  {"-----BEGIN PRIVATE KEY-----", []string{"token"}},

		"email": {"문의 someone@example.com", []string{"email"}},
		"all":   {"/tmp/a@example.com ghp_0123456789abcdef", []string{"local_path", "token", "email"}},

		"id_with_sk":   {"risk-1 task-management-flow-check", nil},
		"short_token":  {"sk-123 Bearer abc", nil},
		"url":          {"https://github.com/o/r/actions/runs/1", nil},
		"package_path": {"npm i @playwright/test@1.66.1", nil},
		"api_path":     {`{"path":"/api/orders","event":"order.submitted"}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Scan(c.text); !slices.Equal(got, c.want) {
				t.Errorf("Scan(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}
