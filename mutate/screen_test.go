package mutate

import (
	"image"
	"image/color"
	"testing"
)

func TestScreens(t *testing.T) {
	// 왼쪽 위가 (0, 0)이 아닌 화면도 같은 크기의 사본이 된다.
	src := image.NewNRGBA(image.Rect(2, 3, 5, 4))
	red := color.NRGBA{200, 10, 0, 255}
	src.SetNRGBA(2, 3, red)
	src.SetNRGBA(3, 3, color.NRGBA{1, 2, 3, 255})
	src.SetNRGBA(4, 3, red)

	inverted := invert(src)
	equal(t, inverted.Bounds(), image.Rect(0, 0, 3, 1))
	equal(t, pixel(inverted, 0, 0), color.NRGBA{55, 245, 255, 255})

	filled, hex := blank(src)
	equal(t, hex, "#c80a00")
	for x := range 3 {
		equal(t, pixel(filled, x, 0), red)
	}
	equal(t, samePixels(src, filled), false)
	equal(t, samePixels(src, invert(inverted)), true)
}
