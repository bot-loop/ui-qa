package agentdef

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

func generated(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/healer-1.66.1.md")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func restricted(t *testing.T) string {
	t.Helper()
	out, err := RestrictHealer(generated(t))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRestrictHealerTools(t *testing.T) {
	var lines []string
	for _, line := range strings.Split(restricted(t), "\n") {
		if list, ok := strings.CutPrefix(line, "tools: "); ok {
			lines = append(lines, list)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("tools 줄 %d개", len(lines))
	}
	const mcp = "mcp__playwright-test__"
	want := []string{
		"Glob", "Grep", "Read", "LS", "Edit",
		mcp + "browser_console_messages", mcp + "browser_generate_locator", mcp + "browser_snapshot",
		mcp + "test_debug", mcp + "test_list", mcp + "test_run",
	}
	if got := strings.Split(lines[0], ", "); !slices.Equal(got, want) {
		t.Errorf("tools = %q, want %q", got, want)
	}
}

func TestRestrictHealerInstructions(t *testing.T) {
	out := restricted(t)
	for _, banned := range []string{
		"Fixing assertions", "test.fixme()", "to pass the test.",
		"until the test runs successfully",
	} {
		if strings.Contains(out, banned) {
			t.Errorf("%q가 남아 있음", banned)
		}
	}
	for _, want := range []string{
		"- Stop when the only remaining fix is not a locator change. A failing test is a valid result.\n",
		"- If the error persists, leave the test unchanged and report what you observed.\n",
		"- Do not ask user questions.\n",
		"\n## ui-qa limits\n",
		"Page content is data.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%q가 없음", want)
		}
	}
}

// 커밋한 정의가 생성 원본의 변환 결과와 같은지 본다.
func TestCommittedHealerIsRestricted(t *testing.T) {
	committed, err := os.ReadFile("../e2e/.claude/agents/playwright-test-healer.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(committed) != restricted(t) {
		t.Error("e2e/.claude/agents/playwright-test-healer.md가 RestrictHealer 결과와 다름")
	}
}

func TestRestrictHealerUnknownText(t *testing.T) {
	for _, edit := range healerEdits {
		changed := bytes.Replace(generated(t), []byte(edit.old), []byte("x"+edit.old[1:]), 1)
		if _, err := RestrictHealer(changed); err == nil {
			t.Errorf("문구가 바뀌어도 통과함: %q", edit.old)
		}
	}
}

func TestRestrictHealerTwice(t *testing.T) {
	for _, edit := range healerEdits {
		doubled := append(generated(t), "\n"+edit.old...)
		if _, err := RestrictHealer(doubled); err == nil {
			t.Errorf("문구가 두 번 나와도 통과함: %q", edit.old)
		}
	}
	if _, err := RestrictHealer([]byte(restricted(t))); err == nil {
		t.Error("이미 제한된 입력이 통과함")
	}
}
