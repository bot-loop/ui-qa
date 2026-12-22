package judge

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// picture는 w x h 흰 화면에서 앞 dots개 픽셀을 검게 칠한다.
func picture(w, h, dots int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		c := color.NRGBA{255, 255, 255, 255}
		if i < dots {
			c = color.NRGBA{0, 0, 0, 255}
		}
		img.SetNRGBA(i%w, i/w, c)
	}
	return img
}

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDiffRatio(t *testing.T) {
	if got := diffRatio(picture(10, 10, 0), picture(10, 10, 3)); got != 0.03 {
		t.Errorf("diffRatio() = %g", got)
	}
	// 색 값이 1만 달라도 다른 픽셀이다.
	near := picture(10, 10, 0)
	near.SetNRGBA(9, 9, color.NRGBA{255, 255, 254, 255})
	if got := diffRatio(picture(10, 10, 0), near); got != 0.01 {
		t.Errorf("diffRatio() = %g", got)
	}
}

func TestLoadBaselines(t *testing.T) {
	e := Expectation{TC: "demo-order", Screens: []Screen{{Name: "order-done"}, {Name: "absent"}}}
	write := func(data []byte) string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "screens", "demo-order"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "screens", "demo-order", "order-done.png"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	got, err := LoadBaselines(write(pngBytes(t, picture(2, 2, 0))), e)
	if err != nil || len(got) != 1 || got["order-done"] == nil {
		t.Errorf("LoadBaselines() = %v, %v", got, err)
	}
	if _, err := LoadBaselines(write([]byte("not png")), e); err == nil {
		t.Error("PNG가 아닌 기준 화면을 받음")
	}
}
