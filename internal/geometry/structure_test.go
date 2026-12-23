package geometry

import (
	"bytes"
	"image"
	"testing"
)

func TestStructureShowsTrayOpeningAtCorrectWidth(t *testing.T) {
	tray := Spec{Shape: "tray", SizeCM: Size{18, 14, 2.5}, WallCM: 0.4, RadiusCM: 0.8}
	box := tray
	box.Shape, box.WallCM = "box", 0
	const size = 512
	for _, angle := range [][2]float64{{0, 90}, {-90, 0}, {90, 0}, {180, 0}} {
		camera := FitCamera(tray, angle[0], angle[1], size, size)
		guide, err := RenderStructure([]Instance{{Spec: tray}}, camera, size, size)
		if err != nil {
			t.Fatal(err)
		}
		if angle[1] == 0 {
			solid, err := RenderStructure([]Instance{{Spec: box}}, camera, size, size)
			if err != nil || !bytes.Equal(guide.Pix, solid.Pix) {
				t.Fatalf("view %v should show only the same exterior as a solid model: %v", angle, err)
			}
			continue
		}
		center := guide.GrayAt(size/2, size/2)
		xOuter, _, _ := Project([3]float64{tray.SizeCM.W / 2, 0, tray.SizeCM.H}, camera, size, size)
		xInner, _, _ := Project([3]float64{tray.SizeCM.W/2 - tray.WallCM, 0, tray.SizeCM.H}, camera, size, size)
		for x := size / 2; float64(x)+0.5 < xOuter; x++ {
			pixel := guide.GrayAt(x, size/2)
			wantRim := float64(x)+0.5 >= xInner
			if wantRim && pixel.Y <= center.Y || !wantRim && pixel != center {
				t.Fatalf("unexpected rim/floor at x=%d, inner edge x=%.2f: %v, floor %v", x, xInner, pixel, center)
			}
		}
	}
}

func TestStructureLeavesFlatTopSurfacesUnbroken(t *testing.T) {
	const size = 256
	for _, shape := range []string{"box", "hinged_box", "platform", "table", "cylinder"} {
		t.Run(shape, func(t *testing.T) {
			spec := Spec{Shape: shape, SizeCM: Size{18, 14, 2.5}}
			camera := FitCamera(spec, 0, 90, size, size)
			instances := []Instance{{Spec: spec}}
			guide, err := RenderStructure(instances, camera, size, size)
			if err != nil {
				t.Fatal(err)
			}
			mask, err := Silhouette(instances, camera, size, size)
			if err != nil {
				t.Fatal(err)
			}
			background, surface := guide.GrayAt(0, 0), guide.GrayAt(size/2, size/2)
			if surface == background {
				t.Fatal("flat top is not visible")
			}
			for y := range size {
				for x := range size {
					want := background
					if mask.AlphaAt(x, y).A != 0 {
						want = surface
					}
					if pixel := guide.GrayAt(x, y); pixel != want {
						t.Fatalf("unexpected detail at %v: %v, want %v", image.Pt(x, y), pixel, want)
					}
				}
			}
		})
	}
}
