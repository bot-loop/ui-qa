package judge

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bot-loop/ui-qa/report"
)

// Baselines는 TC id와 화면 이름별 기준 화면이다.
type Baselines map[string]map[string]image.Image

// LoadBaselines는 dir/screens/<TC id>/<이름>.png 가운데 e가 선언한 화면을 읽는다.
// 파일이 없는 화면은 결과에 없고, 있는데 읽지 못하면 오류다.
func LoadBaselines(dir string, e Expectation) (map[string]image.Image, error) {
	images := map[string]image.Image{}
	for _, s := range e.Screens {
		name := filepath.Join(dir, "screens", e.TC, s.Name+".png")
		data, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		images[s.Name] = img
	}
	return images, nil
}

// screenReasons는 선언한 화면의 비교 결과를 코드별로 모은다.
func screenReasons(e Expectation, attachments []report.Attachment, baselines map[string]image.Image) map[string][]Reason {
	found := map[string][]Reason{}
	add := func(code, detail string) {
		found[code] = append(found[code], Reason{Code: code, Detail: detail})
	}
	for _, s := range e.Screens {
		baseline := baselines[s.Name]
		attached := 0
		// 같은 이름의 첨부가 여럿이면 모두 비교한다.
		for _, a := range attachments {
			if a.Name != "screen:"+s.Name {
				continue
			}
			attached++
			got, err := png.Decode(bytes.NewReader(a.Body))
			switch {
			case err != nil:
				add(codeScreenMissing, s.Name+": 첨부 본문이 PNG가 아님")
			case baseline == nil:
				add(codeNoBaseline, s.Name)
			case got.Bounds().Size() != baseline.Bounds().Size():
				add(codeScreenDiff, fmt.Sprintf("%s: 크기 %v, 기준 %v", s.Name, got.Bounds().Size(), baseline.Bounds().Size()))
			default:
				ratio := diffRatio(got, baseline)
				detail := fmt.Sprintf("%s: 다른 픽셀 비율 %g, 허용 %g", s.Name, ratio, s.MaxDiffRatio)
				if ratio > s.MaxDiffRatio {
					add(codeScreenDiff, detail)
				} else if ratio > 0 {
					add(codeScreenDiffSmall, detail)
				}
			}
		}
		if attached == 0 {
			add(codeScreenMissing, s.Name+": 첨부가 없음")
		}
	}
	return found
}

// diffRatio는 크기가 같은 두 화면에서 색이 다른 픽셀의 비율이다. 색 허용값은 없다.
func diffRatio(a, b image.Image) float64 {
	ab, bb := a.Bounds(), b.Bounds()
	different := 0
	for y := range ab.Dy() {
		for x := range ab.Dx() {
			r1, g1, b1, a1 := a.At(ab.Min.X+x, ab.Min.Y+y).RGBA()
			r2, g2, b2, a2 := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				different++
			}
		}
	}
	return float64(different) / float64(ab.Dx()*ab.Dy())
}
