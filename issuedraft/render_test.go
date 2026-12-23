package issuedraft

import (
	"bytes"
	"os"
	"testing"

	"github.com/yuin/goldmark"
)

// golden 초안의 trace 명령은 CommonMark에서 코드 블록이어야 한다.
func TestGoldenTraceCommandIsCodeBlock(t *testing.T) {
	md, err := os.ReadFile("testdata/failed/body.md")
	if err != nil {
		t.Fatal(err)
	}
	var html bytes.Buffer
	if err := goldmark.Convert(md, &html); err != nil {
		t.Fatal(err)
	}
	want := "<pre><code>npx playwright show-trace demo-order/trace.zip\n</code></pre>"
	if !bytes.Contains(html.Bytes(), []byte(want)) {
		t.Errorf("코드 블록이 아님: %s", html.String())
	}
}
