package pipeline

import (
	"image"
	"image/color"
	"testing"
)

func TestGreenTrimAndEqualSlices(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 750, 6000))
	for y := 0; y < 6000; y++ {
		for x := 0; x < 750; x++ {
			im.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255})
		}
	}
	if DetailSlices(im) != nil {
		t.Fatal("all-green screen should be skipped")
	}
	for y := 10; y < 3311; y++ {
		for x := 0; x < 750; x++ {
			im.SetNRGBA(x, y, color.NRGBA{245, 245, 245, 255})
		}
	}
	parts := DetailSlices(im)
	if len(parts) != 3 {
		t.Fatal(len(parts))
	}
	sum := 0
	for _, p := range parts {
		if p.Bounds().Dx() != 750 || p.Bounds().Dy() > 1500 {
			t.Fatal(p.Bounds())
		}
		sum += p.Bounds().Dy()
	}
	if sum != 3301 || parts[0].Bounds().Dy() != 1101 || parts[2].Bounds().Dy() != 1099 {
		t.Fatal("slice boundary differs from export.sh", sum)
	}
}
