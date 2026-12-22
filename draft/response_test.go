package draft

import (
	"context"
	"os"
	"testing"
)

// 저장소의 합성 응답이 저장소의 기획 문서와 데모 앱에 맞는지 확인한다.
func TestSyntheticResponse(t *testing.T) {
	text, err := os.ReadFile("../specs/demo-shop.md")
	if err != nil {
		t.Fatal(err)
	}
	demoApp, err := DemoApp()
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := Generate(context.Background(), Recorded{"testdata/synthetic-demo-shop.json"},
		Spec{Path: "specs/demo-shop.md", Text: string(text)}, demoApp)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cases) != 2 || result.Moved != 1 || len(result.Cases[0].Steps) != 3 ||
		len(result.Cases[0].Gaps) != 1 || len(result.Cases[1].Steps) != 0 || result.Cases[1].Gaps[0].Kind != "conflict" {
		t.Errorf("결과 %+v", result)
	}
}
