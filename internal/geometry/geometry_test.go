package geometry

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"testing"
)

func TestModelOutsideDimensions(t *testing.T) {
	for _, spec := range []Spec{
		{Shape: "box", SizeCM: Size{24, 16, 8}},
		{Shape: "hinged_box", SizeCM: Size{24, 16, 8}, RadiusCM: 2},
		{Shape: "tray", SizeCM: Size{24, 16, 8}, WallCM: 1, RadiusCM: 0.5},
		{Shape: "cylinder", SizeCM: Size{24, 16, 8}},
		{Shape: "platform", SizeCM: Size{24, 16, 8}, RadiusCM: 8},
		{Shape: "table", SizeCM: Size{24, 16, 8}, TopCM: 1, LegCM: 2, RadiusCM: 5},
	} {
		t.Run(spec.Shape, func(t *testing.T) {
			mesh := buildTestMesh(t, spec)
			assertBounds(t, mesh, [3]float64{-12, -8, 0}, [3]float64{12, 8, 8})
		})
	}
}

func TestHingedBoxLidRotatesAroundRearHinge(t *testing.T) {
	spec := Spec{Shape: "hinged_box", SizeCM: Size{16, 12, 8}, WallCM: 1, LidAngle: 90}
	mesh := buildTestMesh(t, spec)
	assertBounds(t, mesh, [3]float64{-8, -6, 0}, [3]float64{8, 7, 19})
	if !hasVertex(mesh, [3]float64{8, 6, 7}) || !hasVertex(mesh, [3]float64{8, 6, 19}) {
		t.Fatal("rear hinge did not stay attached or lid did not rotate upward")
	}
	spec.LidAngle = 180
	assertBounds(t, buildTestMesh(t, spec), [3]float64{-8, -6, 0}, [3]float64{8, 18, 7})
}

func TestFitCameraIncludesEntireLidAtDifferentViews(t *testing.T) {
	spec := Spec{Shape: "hinged_box", SizeCM: Size{6, 30, 5}, WallCM: 1, LidAngle: 130}
	mesh := buildTestMesh(t, spec)
	const width, height = 120, 260
	for _, angles := range [][2]float64{{0, 0}, {90, 0}, {0, 90}, {30, 30}} {
		camera := FitCamera(spec, angles[0], angles[1], width, height)
		for _, v := range mesh.Vertices {
			x, y, _ := Project(v, camera, width, height)
			if x < width*0.08 || x > width*0.92 || y < height*0.08 || y > height*0.92 {
				t.Fatalf("vertex %v projects outside padded viewport at %v: %.2f, %.2f", v, angles, x, y)
			}
		}
	}
}

func TestRenderProjectsRotatedInstancesWithUniformCMScale(t *testing.T) {
	camera := Camera{Pitch: 90, SpanCM: 12}
	const width, height = 240, 120
	instance := Instance{
		Spec:     Spec{Shape: "box", SizeCM: Size{6, 2, 1}},
		Position: [3]float64{2, 1, 0},
		Rotation: 90,
	}
	img := renderTestImage(t, []Instance{instance}, camera, width, height)
	x, y, z := Project([3]float64{2, 1, 1}, camera, width, height)
	if !closeEnough(x, 140) || !closeEnough(y, 50) || !closeEnough(z, 1) {
		t.Fatalf("unexpected projected point (%.4f, %.4f, %.4f)", x, y, z)
	}
	if pixelAt(img, camera, [3]float64{2, 3.5, 0}).A != 255 {
		t.Fatal("long axis of rotated model should extend along Y")
	}
	if pixelAt(img, camera, [3]float64{4.5, 1, 0}).A != 0 {
		t.Fatal("pixel outside rotated model should remain transparent")
	}
}

func TestRenderCloserGeometryWinsInEitherDrawOrder(t *testing.T) {
	front := Instance{
		Spec:     Spec{Shape: "box", SizeCM: Size{2, 2, 2}, Color: "#FF0000"},
		Position: [3]float64{0, -3, 0},
	}
	back := Instance{
		Spec:     Spec{Shape: "box", SizeCM: Size{2, 2, 2}, Color: "#0000FF"},
		Position: [3]float64{0, 3, 0},
	}
	camera := Camera{SpanCM: 4, Target: [3]float64{0, 0, 1}}
	one := renderTestImage(t, []Instance{front, back}, camera, 64, 64)
	two := renderTestImage(t, []Instance{back, front}, camera, 64, 64)
	if !bytes.Equal(one.Pix, two.Pix) {
		t.Fatal("occlusion depends on draw order")
	}
	if got := one.NRGBAAt(32, 32); got.R == 0 || got.B != 0 || got.A != 255 {
		t.Fatalf("rear object is visible through front object: %v", got)
	}
}

func TestSilhouetteAtNativeSizeMatchesRenderFraming(t *testing.T) {
	spec := Spec{Shape: "hinged_box", SizeCM: Size{16, 12, 8}, WallCM: 1, RadiusCM: 2, LidAngle: 110}
	const size = 1024
	camera := FitCamera(spec, 25, 32, size, size)
	position := [3]float64{2, -3, 4}
	camera.Yaw += 90
	camera.Target = [3]float64{position[0] - camera.Target[1], position[1] + camera.Target[0], position[2] + camera.Target[2]}
	instances := []Instance{
		{Spec: spec, Position: position, Rotation: 90},
		{Spec: Spec{Shape: "box", SizeCM: Size{6, 6, 4}}, Position: [3]float64{8, 3, 4}},
	}
	render := renderTestImage(t, instances, camera, size, size)
	mask, err := Silhouette(instances, camera, 3*size, 3*size)
	if err != nil {
		t.Fatal(err)
	}
	if want := image.Rect(0, 0, 3072, 3072); mask.Bounds() != want {
		t.Fatalf("mask bounds = %v, want %v", mask.Bounds(), want)
	}
	for y := range size {
		for x := range size {
			if got, want := mask.AlphaAt(3*x+1, 3*y+1).A, render.NRGBAAt(x, y).A; got != want {
				t.Fatalf("coverage at (%d,%d) = %d, want %d", x, y, got, want)
			}
		}
	}
}

func TestSilhouetteRejectsInvalidViewport(t *testing.T) {
	camera := Camera{SpanCM: 10}
	for _, size := range [][2]int{{0, 3072}, {3072, -1}, {6400, 6400}, {math.MaxInt, math.MaxInt}} {
		if _, err := Silhouette(nil, camera, size[0], size[1]); err == nil {
			t.Errorf("Silhouette accepted invalid size %v", size)
		}
	}
	if _, err := Silhouette(nil, Camera{}, 20, 20); err == nil {
		t.Error("Silhouette accepted invalid camera")
	}
	instance := Instance{Spec: Spec{Shape: "box", SizeCM: Size{4, 3, 2}}, Rotation: math.Inf(1)}
	if _, err := Silhouette([]Instance{instance}, camera, 20, 20); err == nil {
		t.Error("Silhouette accepted invalid instance")
	}
}

func TestTrayCavityAndRoundedCorners(t *testing.T) {
	tray := Instance{Spec: Spec{Shape: "tray", SizeCM: Size{10, 8, 3}, WallCM: 1, RadiusCM: 2, Color: "#FF0000"}}
	probe := Instance{Spec: Spec{Shape: "box", SizeCM: Size{0.5, 0.5, 0.5}, Color: "#00FF00"}}
	camera := Camera{Pitch: 90, SpanCM: 12}
	origin := [3]float64{}
	img := renderTestImage(t, []Instance{probe, tray}, camera, 120, 120)
	if got := pixelAt(img, camera, origin); got.R == 0 || got.G != 0 || got.A != 255 {
		t.Fatalf("tray floor did not cover object below it: %v", got)
	}
	probe.Position[2] = 1
	img = renderTestImage(t, []Instance{probe, tray}, camera, 120, 120)
	if got := pixelAt(img, camera, origin); got.R != 0 || got.G == 0 || got.A != 255 {
		t.Fatalf("object above floor was occluded in tray cavity: %v", got)
	}
	if got := pixelAt(img, camera, [3]float64{4.75, 3.75, 0}); got.A != 0 {
		t.Fatalf("outside corner is not rounded: %v", got)
	}
	probe.Position[0] = 4.5
	img = renderTestImage(t, []Instance{probe, tray}, camera, 120, 120)
	if got := pixelAt(img, camera, probe.Position); got.R == 0 || got.G != 0 || got.A != 255 {
		t.Fatalf("tray rim did not cover object below it: %v", got)
	}
}

func TestTableHasFourDistinctLegs(t *testing.T) {
	spec := Spec{Shape: "table", SizeCM: Size{14, 8, 10}, TopCM: 2, LegCM: 1.5}
	// At the level of the legs a side view shows an open gap, and a view from
	// below allows testing the four leg endpoints independently of the tabletop.
	side := Camera{SpanCM: 16, Target: [3]float64{0, 0, 5}}
	img := renderTestImage(t, []Instance{{Spec: spec}}, side, 160, 160)
	if got := pixelAt(img, side, [3]float64{0, 0, 5}); got.A != 0 {
		t.Fatalf("table legs obscure the center gap: %v", got)
	}
	// Cover the underside of the top with a shallow contrasting platform. The
	// four leg bases should still appear in front of it when viewed from below.
	cover := Instance{
		Spec:     Spec{Shape: "platform", SizeCM: Size{14, 8, 1}, Color: "#0000FF"},
		Position: [3]float64{0, 0, 5},
	}
	below := Camera{Pitch: -90, SpanCM: 16}
	img = renderTestImage(t, []Instance{cover, {Spec: spec}}, below, 160, 160)
	for _, x := range []float64{-5.9, 5.9} {
		for _, y := range []float64{-2.9, 2.9} {
			if got := pixelAt(img, below, [3]float64{x, y, 0}); got.R == 0 || got.A != 255 {
				t.Fatalf("leg at (%.1f, %.1f) does not extend below cover: %v", x, y, got)
			}
		}
	}
	if got := pixelAt(img, below, [3]float64{}); got.R != 0 || got.B == 0 || got.A != 255 {
		t.Fatalf("underside gap was covered by legs: %v", got)
	}
}

func TestGeometryRejectsInvalidParameters(t *testing.T) {
	for _, spec := range []Spec{
		{Shape: "orb", SizeCM: Size{4, 3, 2}},
		{Shape: "box", SizeCM: Size{math.NaN(), 3, 2}},
		{Shape: "box", SizeCM: Size{4, 0, 2}},
		{Shape: "box", SizeCM: Size{4, 3, 2}, Color: "blue"},
		{Shape: "cylinder", SizeCM: Size{4, 3, 2}, RadiusCM: 1},
		{Shape: "hinged_box", SizeCM: Size{4, 3, 2}, WallCM: 1},
		{Shape: "tray", SizeCM: Size{4, 3, 2}, WallCM: -0.1},
		{Shape: "table", SizeCM: Size{4, 3, 2}, LegCM: 1.5},
	} {
		if _, err := Build(spec); err == nil {
			t.Errorf("Build accepted %+v", spec)
		}
	}
	for _, camera := range []Camera{{}, {Pitch: 91, SpanCM: 10}, {Yaw: math.Inf(1), SpanCM: 10}} {
		if _, err := Render(nil, camera, 20, 20); err == nil {
			t.Errorf("Render accepted %+v", camera)
		}
	}
	invalid := Instance{Spec: Spec{Shape: "box", SizeCM: Size{4, 3, 2}}, Position: [3]float64{0, math.NaN(), 0}}
	if _, err := Render([]Instance{invalid}, Camera{SpanCM: 10}, 20, 20); err == nil {
		t.Fatal("Render accepted a non-finite instance coordinate")
	}
}

func buildTestMesh(t *testing.T, spec Spec) Mesh {
	t.Helper()
	mesh, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(mesh.Triangles) == 0 {
		t.Fatal("empty mesh")
	}
	return mesh
}

func assertBounds(t *testing.T, mesh Mesh, expectedMin, expectedMax [3]float64) {
	t.Helper()
	minima, maxima := mesh.Vertices[0], mesh.Vertices[0]
	for _, v := range mesh.Vertices {
		for axis, n := range v {
			minima[axis] = math.Min(minima[axis], n)
			maxima[axis] = math.Max(maxima[axis], n)
		}
	}
	for axis := range minima {
		if !closeEnough(minima[axis], expectedMin[axis]) || !closeEnough(maxima[axis], expectedMax[axis]) {
			t.Fatalf("bounds are %v–%v, want %v–%v", minima, maxima, expectedMin, expectedMax)
		}
	}
}

func hasVertex(mesh Mesh, expected [3]float64) bool {
	for _, v := range mesh.Vertices {
		if closeEnough(v[0], expected[0]) && closeEnough(v[1], expected[1]) && closeEnough(v[2], expected[2]) {
			return true
		}
	}
	return false
}

func closeEnough(a, b float64) bool {
	return math.Abs(a-b) < 1e-10
}

func renderTestImage(t *testing.T, instances []Instance, camera Camera, width, height int) *image.NRGBA {
	t.Helper()
	img, err := Render(instances, camera, width, height)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func pixelAt(img *image.NRGBA, camera Camera, point [3]float64) color.NRGBA {
	x, y, _ := Project(point, camera, img.Rect.Dx(), img.Rect.Dy())
	return img.NRGBAAt(int(x), int(y))
}
