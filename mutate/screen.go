package mutate

import (
	"fmt"
	"image"
	"image/color"
)

// pixel은 (x, y)의 8비트 색이다. 좌표는 화면의 왼쪽 위가 (0, 0)이다.
func pixel(img image.Image, x, y int) color.NRGBA {
	corner := img.Bounds().Min
	return color.NRGBAModel.Convert(img.At(corner.X+x, corner.Y+y)).(color.NRGBA)
}

// invert는 투명도를 두고 색을 뒤집은 사본이다.
func invert(src image.Image) image.Image {
	size := src.Bounds().Size()
	dst := image.NewNRGBA(image.Rectangle{Max: size})
	for y := range size.Y {
		for x := range size.X {
			c := pixel(src, x, y)
			dst.SetNRGBA(x, y, color.NRGBA{255 - c.R, 255 - c.G, 255 - c.B, c.A})
		}
	}
	return dst
}

// blank는 src에서 가장 많은 색 하나로 채운 화면과 그 색이다. 수가 같으면 먼저 그 수에 이른 색이다.
func blank(src image.Image) (image.Image, string) {
	size := src.Bounds().Size()
	count := map[color.NRGBA]int{}
	var most color.NRGBA
	for y := range size.Y {
		for x := range size.X {
			c := pixel(src, x, y)
			count[c]++
			if count[c] > count[most] {
				most = c
			}
		}
	}
	dst := image.NewNRGBA(image.Rectangle{Max: size})
	for y := range size.Y {
		for x := range size.X {
			dst.SetNRGBA(x, y, most)
		}
	}
	return dst, fmt.Sprintf("#%02x%02x%02x", most.R, most.G, most.B)
}

// samePixels는 judge의 화면 비교처럼 색을 허용값 없이 견준다. 두 화면의 크기는 같다.
func samePixels(a, b image.Image) bool {
	ac, bc := a.Bounds().Min, b.Bounds().Min
	for y := range a.Bounds().Dy() {
		for x := range a.Bounds().Dx() {
			r1, g1, b1, a1 := a.At(ac.X+x, ac.Y+y).RGBA()
			r2, g2, b2, a2 := b.At(bc.X+x, bc.Y+y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}
