package geometry

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
)

func TestRenderTextureFollowsModelRotation(t *testing.T) {
	spec := Spec{Shape: "box", SizeCM: Size{8, 6, 4}}
	const size = 120
	front := FitCamera(spec, 0, 0, size, size)
	angled := FitCamera(spec, 45, 0, size, size)
	right := FitCamera(spec, 90, 0, size, size)
	red := color.NRGBA{R: 225, G: 55, B: 70, A: 255}
	blue := color.NRGBA{R: 30, G: 95, B: 230, A: 255}
	green := color.NRGBA{R: 10, G: 190, B: 95, A: 255}
	pattern := textureColorImage(size, red)
	draw.Draw(pattern, image.Rect(size/2, 0, size, size), image.NewUniform(blue), image.Point{}, draw.Src)
	instance := Instance{Spec: spec, Textures: []TextureView{
		{Image: textureColorImage(size, color.NRGBA{R: 255, B: 255, A: 255}), Camera: angled},
		{Image: pattern, Camera: front},
		{Image: textureColorImage(size, green), Camera: right},
	}}
	points := []struct {
		local [3]float64
		color color.NRGBA
	}{
		{[3]float64{-2, -3, 2}, red},
		{[3]float64{2, -3, 2}, blue},
		{[3]float64{4, 0, 2}, green},
	}
	for _, yaw := range []float64{25, 65} {
		camera := FitCamera(spec, yaw, 10, 220, 180)
		img := renderTestImage(t, []Instance{instance}, camera, 220, 180)
		rotated := instance
		rotated.Position = [3]float64{18, -12, 3}
		rotated.Rotation = 90
		rotatedCamera := camera
		rotatedCamera.Yaw += 90
		rotatedCamera.Target = [3]float64{18 - camera.Target[1], -12 + camera.Target[0], 3 + camera.Target[2]}
		rotatedImage := renderTestImage(t, []Instance{rotated}, rotatedCamera, 220, 180)
		for _, point := range points {
			if got := pixelAt(img, camera, point.local); got != point.color {
				t.Fatalf("local point %v at yaw %g = %v, want %v", point.local, yaw, got, point.color)
			}
			world := [3]float64{18 - point.local[1], -12 + point.local[0], 3 + point.local[2]}
			if got := pixelAt(rotatedImage, rotatedCamera, world); got != point.color {
				t.Fatalf("rotated point %v at yaw %g = %v, want %v", world, yaw, got, point.color)
			}
		}
	}
}

func TestRenderTextureSkipsOccludedSurfaceInReference(t *testing.T) {
	spec := Spec{Shape: "tray", SizeCM: Size{12, 10, 4}, WallCM: 1}
	const size = 180
	low := FitCamera(spec, 0, 10, size, size)
	high := FitCamera(spec, 0, 50, size, size)
	out := FitCamera(spec, 0, 40, size, size)
	orange := color.NRGBA{R: 250, G: 100, B: 15, A: 255}
	cyan := color.NRGBA{R: 15, G: 180, B: 245, A: 255}
	frontWall := [3]float64{0, -5, 2}
	innerRearWall := [3]float64{0, 4, 2}
	bare := renderTestImage(t, []Instance{{Spec: spec}}, out, size, size)
	for _, tc := range []struct {
		name string
		size int
	}{{"original", size}, {"high resolution", 1254}} {
		t.Run(tc.name, func(t *testing.T) {
			instance := Instance{Spec: spec, Textures: []TextureView{
				{Image: textureColorImage(tc.size, orange), Camera: low},
				{Image: textureColorImage(size, cyan), Camera: high},
			}}
			img := renderTestImage(t, []Instance{instance}, out, size, size)
			if got := pixelAt(img, out, frontWall); got != orange {
				t.Fatalf("front wall = %v, want the more direct reference %v", got, orange)
			}
			if got := pixelAt(img, out, innerRearWall); got != cyan {
				t.Fatalf("inner rear wall = %v, want the reference that can see it %v", got, cyan)
			}
			instance.Textures = instance.Textures[:1]
			hidden := renderTestImage(t, []Instance{instance}, out, size, size)
			if got, want := pixelAt(hidden, out, innerRearWall), pixelAt(bare, out, innerRearWall); got != want || got.A != 255 {
				t.Fatalf("uncovered rear wall = %v, want opaque base color %v", got, want)
			}
		})
	}
}

func TestRenderTexturePreservesNativePixelDetail(t *testing.T) {
	spec := Spec{Shape: "box", SizeCM: Size{8, 6, 4}}
	const width, height = 1024, 512
	camera := FitCamera(spec, 0, 0, width, height)
	origin := image.Pt(17, 23)
	texture := image.NewNRGBA(image.Rect(0, 0, width*3, height*3).Add(origin))
	dark := color.NRGBA{R: 20, G: 30, B: 40, A: 255}
	bright := color.NRGBA{R: 240, G: 160, B: 70, A: 255}
	draw.Draw(texture, texture.Bounds(), image.NewUniform(dark), image.Point{}, draw.Src)
	// The output center projects onto one source texel. Reducing the input
	// before sampling would blur its one-pixel stripe into the background.
	const x = width/2 + 5
	stripe := image.Rect(3*x+1, 0, 3*x+2, height*3).Add(origin)
	draw.Draw(texture, stripe, image.NewUniform(bright), image.Point{}, draw.Src)
	instance := Instance{Spec: spec, Textures: []TextureView{{Image: texture, Camera: camera}}}
	got := renderTestImage(t, []Instance{instance}, camera, width, height)
	if pixel := got.NRGBAAt(x, height/2); pixel != bright {
		t.Fatalf("native stripe = %v, want %v", pixel, bright)
	}
	if pixel := got.NRGBAAt(x+1, height/2); pixel != dark {
		t.Fatalf("texel next to stripe = %v, want %v", pixel, dark)
	}
}

func TestRenderHighResolutionTextureDoesNotMixFacesAtEdge(t *testing.T) {
	spec := Spec{Shape: "box", SizeCM: Size{8, 6, 4}}
	const sourceSize, outputSize, rowAboveEdge = 1254, 1024, 487
	camera := Camera{Pitch: 45, SpanCM: 12}
	// The edge falls between two source texels that share a single output
	// pixel. Bilinear interpolation may use only the texel on its own face.
	edgeY := (rowAboveEdge+0.5)*sourceSize/outputSize + 0.1
	_, projectedY, _ := Project([3]float64{0, -3, 4}, camera, sourceSize, sourceSize)
	shift := (edgeY - projectedY) * camera.SpanCM / sourceSize * (math.Sqrt2 / 2)
	camera.Target = [3]float64{0, shift, shift}
	top := color.NRGBA{R: 230, G: 40, B: 20, A: 255}
	front := color.NRGBA{R: 30, G: 70, B: 230, A: 255}
	texture := textureColorImage(sourceSize, top)
	draw.Draw(texture, image.Rect(0, int(math.Ceil(edgeY-0.5)), sourceSize, sourceSize), image.NewUniform(front), image.Point{}, draw.Src)
	instance := Instance{Spec: spec, Textures: []TextureView{{Image: texture, Camera: camera}}}
	got := renderTestImage(t, []Instance{instance}, camera, outputSize, outputSize)
	if pixel := got.NRGBAAt(outputSize/2, rowAboveEdge); pixel != top {
		t.Fatalf("top face at the edge = %v, want %v", pixel, top)
	}
	if pixel := got.NRGBAAt(outputSize/2, rowAboveEdge+1); pixel != front {
		t.Fatalf("front face at the edge = %v, want %v", pixel, front)
	}
}

func TestRenderTexturePreservesMeshCoverage(t *testing.T) {
	spec := Spec{Shape: "box", SizeCM: Size{8, 6, 4}}
	const captureSize = 48
	camera := FitCamera(spec, 0, 0, captureSize, captureSize)
	mask := renderTestImage(t, []Instance{{Spec: spec}}, camera, captureSize, captureSize)
	origin := image.Pt(17, 23)
	texture := image.NewNRGBA(mask.Bounds().Add(origin))
	blue := color.NRGBA{R: 10, G: 60, B: 230, A: 255}
	for y := range captureSize {
		for x := range captureSize {
			pixel := blue
			if mask.NRGBAAt(x, y).A == 0 {
				pixel = color.NRGBA{R: 255, B: 255, A: 255}
			}
			if image.Pt(x, y).In(image.Rect(20, 20, 28, 28)) {
				pixel = color.NRGBA{R: 255, B: 255, A: 128}
			}
			texture.SetNRGBA(x+origin.X, y+origin.Y, pixel)
		}
	}
	const size = 180
	bare := renderTestImage(t, []Instance{{Spec: spec}}, camera, size, size)
	withTexture := renderTestImage(t, []Instance{{Spec: spec, Textures: []TextureView{{Image: texture, Camera: camera}}}}, camera, size, size)
	texturedPixels := 0
	for y := range size {
		for x := range size {
			base, sampled := bare.NRGBAAt(x, y), withTexture.NRGBAAt(x, y)
			if sampled.A != base.A {
				t.Fatalf("texture changed mesh coverage at (%d, %d) from %d to %d", x, y, base.A, sampled.A)
			}
			if sampled == blue {
				texturedPixels++
			} else if sampled != base {
				t.Fatalf("invalid reference color sampled at (%d, %d): %v", x, y, sampled)
			}
		}
	}
	if texturedPixels < 1000 {
		t.Fatalf("only %d visible pixels received texture", texturedPixels)
	}
	if got, want := withTexture.NRGBAAt(size/2, size/2), bare.NRGBAAt(size/2, size/2); got != want {
		t.Fatalf("nonopaque source changed mesh color to %v, want %v", got, want)
	}
}

func TestRenderRejectsInvalidTextureViews(t *testing.T) {
	spec := Spec{Shape: "box", SizeCM: Size{8, 6, 4}}
	camera := FitCamera(spec, 0, 0, 16, 16)
	var nilImage *image.NRGBA
	for _, view := range []TextureView{
		{Camera: camera},
		{Image: nilImage, Camera: camera},
		{Image: image.NewNRGBA(image.Rect(0, 0, 0, 16)), Camera: camera},
		{Image: &image.NRGBA{Rect: image.Rect(0, 0, maxNativeImagePixels+1, 1)}, Camera: camera},
		{Image: image.NewNRGBA(image.Rect(0, 0, 16, 16)), Camera: Camera{}},
	} {
		if _, err := Render([]Instance{{Spec: spec, Textures: []TextureView{view}}}, camera, 16, 16); err == nil {
			t.Fatalf("Render accepted invalid capture %+v", view)
		}
	}
	if _, err := Render([]Instance{{Spec: spec, Textures: make([]TextureView, maxTextureViews+1)}}, camera, 16, 16); err == nil {
		t.Fatal("Render accepted too many reference views")
	}
	view := TextureView{Image: textureColorImage(1254, color.NRGBA{R: 200, A: 255}), Camera: camera}
	instances := make([]Instance, 13)
	for i := range instances {
		instances[i] = Instance{Spec: spec, Textures: []TextureView{view, view, view, view, view, view}}
	}
	if _, err := Render(instances[:12], camera, 16, 16); err != nil {
		t.Fatalf("Render rejected twelve models sharing six high-resolution views: %v", err)
	}
	if _, err := Render(instances, camera, 16, 16); err == nil {
		t.Fatal("Render accepted an oversized reference workload")
	}
}

func textureColorImage(size int, pixel color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), image.NewUniform(pixel), image.Point{}, draw.Src)
	return img
}
