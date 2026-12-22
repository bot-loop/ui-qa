package guard

import (
	"testing"
)

const (
	draftCase    = "id: a\nstatus: draft\n"
	approvedCase = "id: a\nstatus: approved\n"
)

func TestCheckCases(t *testing.T) {
	const name = "tc/a.yaml"
	file := func(path, content string) Files { return Files{path: []byte(content)} }
	for label, c := range map[string]struct {
		base, head         Files
		violations, review []string
	}{
		"approve":          {file(name, draftCase), file(name, approvedCase), []string{"case_approved tc/a.yaml:1"}, nil},
		"approved_added":   {nil, file(name, approvedCase), []string{"case_approved tc/a.yaml:1"}, nil},
		"approved_edited":  {file(name, approvedCase), file(name, approvedCase+"title: x\n"), []string{"case_approved tc/a.yaml:1"}, nil},
		"approved_revoked": {file(name, approvedCase), file(name, draftCase), []string{"case_approved tc/a.yaml:1"}, nil},
		"approved_deleted": {file(name, approvedCase), nil, []string{"case_approved tc/a.yaml:1"}, nil},
		"draft_added":      {nil, file(name, draftCase), nil, []string{"case_draft tc/a.yaml:1"}},
		"draft_edited":     {file(name, draftCase), file(name, draftCase+"title: x\n"), nil, []string{"case_draft tc/a.yaml:1"}},
		"draft_deleted":    {file(name, draftCase), nil, nil, []string{"case_draft tc/a.yaml:1"}},
		"unchanged":        {file(name, approvedCase), file(name, approvedCase), nil, nil},
		"readme":           {file("tc/README.md", "a"), file("tc/README.md", "b"), nil, nil},
		"duplicate_status": {nil, file(name, "status: draft\nstatus: approved\n"), []string{"unreadable tc/a.yaml:1"}, nil},
		"second_document":  {nil, file(name, draftCase+"---\n"+approvedCase), []string{"unreadable tc/a.yaml:1"}, nil},
		"unknown_status":   {nil, file(name, "status: done\n"), []string{"unreadable tc/a.yaml:1"}, nil},
		"no_status":        {nil, file(name, "id: a\n"), []string{"unreadable tc/a.yaml:1"}, nil},
		"broken_before":    {file(name, "{"), file(name, draftCase), []string{"unreadable tc/a.yaml:1"}, nil},
		"other_file":       {nil, file("tc/a.yml", draftCase), []string{"unreadable tc/a.yml:1"}, nil},
		"subfolder":        {nil, file("tc/x/a.yaml", draftCase), []string{"unreadable tc/x/a.yaml:1"}, nil},
		"nested_readme":    {nil, file("tc/x/README.md", draftCase), []string{"unreadable tc/x/README.md:1"}, nil},
	} {
		t.Run(label, func(t *testing.T) {
			report := newReport()
			checkCases(c.base, c.head, &report)
			equal(t, "violations", report.Violations, c.violations)
			equal(t, "review", report.Review, c.review)
		})
	}
}

func TestCheckCommitsReadsCases(t *testing.T) {
	r := newRepo(t)
	r.write("e2e/tests/a.spec.ts", "await expect(a).toBe(1);\n")
	r.write("tc/a.yaml", draftCase)
	base := r.commit()
	r.write("e2e/tests/a.spec.ts", "await expect(a).toBe(2);\n")
	r.write("tc/a.yaml", approvedCase)
	head := r.commit()

	got, err := CheckCommits(t.Context(), r.dir, base, head)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "violations", got.Violations, []string{"assertion_changed e2e/tests/a.spec.ts:1", "case_approved tc/a.yaml:1"})

	if _, err := CheckCommits(t.Context(), r.dir, "nope", head); err == nil {
		t.Error("없는 base가 통과함")
	}
}

func TestCheckCommitsCaseSymlink(t *testing.T) {
	r := newRepo(t)
	r.write("other.yaml", approvedCase)
	base := r.commit()
	r.git("update-index", "--add", "--cacheinfo", "120000,"+r.git("rev-parse", "HEAD:other.yaml")+",tc/a.yaml")
	r.git("commit", "-q", "-m", "link")
	if _, err := CheckCommits(t.Context(), r.dir, base, "HEAD"); err == nil {
		t.Error("tc/의 심볼릭 링크를 읽음")
	}
}
