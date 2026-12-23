package geometry

import (
	"fmt"
	"image"
	"math"
)

type Instance struct {
	Spec     Spec          `json:"spec"`
	Position [3]float64    `json:"position"`
	Rotation float64       `json:"rotation"`
	Textures []TextureView `json:"-"`
}

// Camera is orthographic. SpanCM is the vertical span of the viewport. At
// zero yaw it looks from the front (-Y), and at pitch 90 it looks down (-Z).
type Camera struct {
	Yaw    float64    `json:"yaw"`
	Pitch  float64    `json:"pitch"`
	SpanCM float64    `json:"span_cm"`
	Target [3]float64 `json:"target"`
}

const (
	maxCoordinateCM      = 1e6
	maxRenderSize        = 2048
	maxInstances         = 64
	maxNativeImagePixels = 40_000_000
)

func validNativeDimensions(width, height int) bool {
	return width > 0 && height > 0 && width <= maxNativeImagePixels/height
}

func ValidateCamera(camera Camera) error {
	if !finite(camera.Yaw) || !finite(camera.Pitch) || math.Abs(camera.Pitch) > 90 {
		return fmt.Errorf("机位旋转角须有效，俯仰角须在 -90–90 度之间")
	}
	if !finite(camera.SpanCM) || camera.SpanCM < 0.0001 || camera.SpanCM > 1e7 {
		return fmt.Errorf("机位视野须在 0.0001–10000000 厘米之间")
	}
	if !validPosition(camera.Target) {
		return fmt.Errorf("机位目标位置超出范围")
	}
	return nil
}

func DefaultCamera(spec Spec) Camera {
	return FitCamera(spec, 30, 30, 1, 1)
}

// FitCamera centers a prop at the requested view with padding for the supplied
// aspect ratio. The fit includes the lid in its current open position.
func FitCamera(spec Spec, yaw, pitch float64, width, height int) Camera {
	camera := Camera{Yaw: yaw, Pitch: pitch, SpanCM: 1}
	mesh, err := Build(spec)
	if err != nil || width <= 0 || height <= 0 {
		return camera
	}
	frame := newProjector(camera, width, height)
	basis := [3][3]float64{frame.right, frame.up, frame.near}
	minima := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	maxima := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, v := range mesh.Vertices {
		for axis, direction := range basis {
			coordinate := dot(v, direction)
			minima[axis] = math.Min(minima[axis], coordinate)
			maxima[axis] = math.Max(maxima[axis], coordinate)
		}
	}
	for axis, direction := range basis {
		mid := (minima[axis] + maxima[axis]) / 2
		for i := range camera.Target {
			camera.Target[i] += direction[i] * mid
		}
	}
	xSpan := (maxima[0] - minima[0]) * float64(height) / float64(width)
	ySpan := maxima[1] - minima[1]
	camera.SpanCM = math.Max(xSpan, ySpan) * 1.22
	return camera
}

// Project returns pixel coordinates and depth measured toward the camera.
// Larger depth is closer. It uses the same framing as Render.
func Project(point [3]float64, camera Camera, width, height int) (x, y, depth float64) {
	v := newProjector(camera, width, height).project(point)
	return v[0], v[1], v[2]
}

type projector struct {
	target           [3]float64
	right, up, near  [3]float64
	scale            float64
	centerX, centerY float64
}

func newProjector(camera Camera, width, height int) projector {
	sy, cy := math.Sincos(radians(camera.Yaw))
	sp, cp := math.Sincos(radians(camera.Pitch))
	return projector{
		target:  camera.Target,
		right:   [3]float64{cy, sy, 0},
		up:      [3]float64{-sy * sp, cy * sp, cp},
		near:    [3]float64{sy * cp, -cy * cp, sp},
		scale:   float64(height) / camera.SpanCM,
		centerX: float64(width) / 2,
		centerY: float64(height) / 2,
	}
}

func (p projector) project(point [3]float64) [3]float64 {
	local := sub(point, p.target)
	return [3]float64{
		p.centerX + dot(local, p.right)*p.scale,
		p.centerY - dot(local, p.up)*p.scale,
		dot(local, p.near),
	}
}

func validPosition(position [3]float64) bool {
	for _, v := range position {
		if !finite(v) || math.Abs(v) > maxCoordinateCM {
			return false
		}
	}
	return true
}

func radians(degrees float64) float64 {
	return math.Remainder(degrees, 360) * (math.Pi / 180)
}

func dot(a, b [3]float64) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

// Render draws opaque model pixels on a transparent background. Instances are
// positioned in centimeters and rotate around their local vertical axis.
func Render(instances []Instance, camera Camera, width, height int) (*image.NRGBA, error) {
	if width <= 0 || height <= 0 || width > maxRenderSize || height > maxRenderSize {
		return nil, fmt.Errorf("模型预览宽、高须在 1–%d 像素之间", maxRenderSize)
	}
	if err := validateRenderCamera(instances, camera); err != nil {
		return nil, err
	}
	if err := validateTextureViews(instances); err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	if len(instances) == 0 {
		return img, nil
	}
	depth := make([]float64, width*height)
	projection := newProjector(camera, width, height)
	var textureBuffers textureWorkspace
	for index, instance := range instances {
		mesh, err := buildInstance(instance, index)
		if err != nil {
			return nil, err
		}
		var captures []textureCapture
		var planes []texturePlane
		if len(instance.Textures) > 0 {
			captures = textureBuffers.capture(mesh, instance.Textures)
			planes = texturePlanes(mesh)
		}
		baseColor, _ := modelColor(instance.Spec.Color)
		screen := projectInstance(mesh, instance, projection)
		for face, tri := range mesh.Triangles {
			a, b, c := screen[tri[0]], screen[tri[1]], screen[tri[2]]
			// Front faces are clockwise after flipping the screen Y axis.
			area := edge(a, c, b[0], b[1])
			if area <= 1e-12 {
				continue
			}
			p, q, r := mesh.Vertices[tri[0]], mesh.Vertices[tri[1]], mesh.Vertices[tri[2]]
			fallback := litColor(baseColor, cross(sub(q, p), sub(r, p)))
			var candidates []textureCandidate
			if len(captures) > 0 {
				candidates = textureCandidates(captures, tri, planes[face].normal)
			}
			walkTriangle(width, height, a, c, b, area, func(i int, z, wb, wc float64) {
				offset := i * 4
				if img.Pix[offset+3] != 0 && z <= depth[i] {
					return
				}
				depth[i] = z
				pixel := fallback
				for _, candidate := range candidates {
					if sampled, ok := candidate.sample(planes, face, wb, wc); ok {
						pixel = sampled
						break
					}
				}
				copy(img.Pix[offset:offset+4], pixel[:])
			})
		}
	}
	return img, nil
}

// Silhouette renders the same coverage as Render at the supplied image size.
// The orthographic camera is reused as-is, including its framing and target.
func Silhouette(instances []Instance, camera Camera, width, height int) (*image.Alpha, error) {
	if !validNativeDimensions(width, height) {
		return nil, fmt.Errorf("模型轮廓尺寸无效或像素总数超出范围")
	}
	if err := validateRenderCamera(instances, camera); err != nil {
		return nil, err
	}
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	projection := newProjector(camera, width, height)
	cover := func(i int, _, _, _ float64) { mask.Pix[i] = 255 }
	for index, instance := range instances {
		mesh, err := buildInstance(instance, index)
		if err != nil {
			return nil, err
		}
		screen := projectInstance(mesh, instance, projection)
		for _, tri := range mesh.Triangles {
			a, b, c := screen[tri[0]], screen[tri[2]], screen[tri[1]]
			area := edge(a, b, c[0], c[1])
			if area > 1e-12 {
				walkTriangle(width, height, a, b, c, area, cover)
			}
		}
	}
	return mask, nil
}

func validateRenderCamera(instances []Instance, camera Camera) error {
	if len(instances) > maxInstances {
		return fmt.Errorf("单次预览最多支持 %d 个模型", maxInstances)
	}
	return ValidateCamera(camera)
}

func buildInstance(instance Instance, index int) (Mesh, error) {
	if !validPosition(instance.Position) || !finite(instance.Rotation) {
		return Mesh{}, fmt.Errorf("第 %d 个模型的位置或旋转角无效", index+1)
	}
	mesh, err := Build(instance.Spec)
	if err != nil {
		return Mesh{}, fmt.Errorf("第 %d 个模型：%w", index+1, err)
	}
	return mesh, nil
}

func projectInstance(mesh Mesh, instance Instance, projection projector) [][3]float64 {
	sin, cos := math.Sincos(radians(instance.Rotation))
	screen := make([][3]float64, len(mesh.Vertices))
	for i, v := range mesh.Vertices {
		mesh.Vertices[i] = [3]float64{
			v[0]*cos - v[1]*sin + instance.Position[0],
			v[0]*sin + v[1]*cos + instance.Position[1],
			v[2] + instance.Position[2],
		}
		screen[i] = projection.project(mesh.Vertices[i])
	}
	return screen
}

func litColor(base [3]uint8, normal [3]float64) [4]uint8 {
	length := math.Sqrt(dot(normal, normal))
	key := dot(normal, [3]float64{-0.39, -0.53, 0.75}) / length
	fill := dot(normal, [3]float64{0.42, 0.82, 0.38}) / length
	shade := 0.68 + 0.32*math.Max(0, key) + 0.07*math.Max(0, fill)
	return [4]uint8{
		uint8(math.Round(float64(base[0]) * shade)),
		uint8(math.Round(float64(base[1]) * shade)),
		uint8(math.Round(float64(base[2]) * shade)),
		255,
	}
}

func edge(a, b [3]float64, x, y float64) float64 {
	return (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])
}

func triangleBounds(width, height int, a, b, c [3]float64) image.Rectangle {
	left := int(math.Min(float64(width), math.Max(0, math.Floor(min(a[0], b[0], c[0])))))
	right := int(math.Min(float64(width), math.Max(0, math.Ceil(max(a[0], b[0], c[0])))))
	top := int(math.Min(float64(height), math.Max(0, math.Floor(min(a[1], b[1], c[1])))))
	bottom := int(math.Min(float64(height), math.Max(0, math.Ceil(max(a[1], b[1], c[1])))))
	return image.Rect(left, top, right, bottom)
}

func walkTriangle(width, height int, a, b, c [3]float64, area float64, visit func(index int, z, wb, wc float64)) {
	bounds := triangleBounds(width, height, a, b, c)
	margin := -area * 1e-12
	invArea := 1 / area
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		py := float64(y) + 0.5
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			px := float64(x) + 0.5
			if edge(b, c, px, py) < margin {
				continue
			}
			wb, wc := edge(c, a, px, py), edge(a, b, px, py)
			if wb < margin || wc < margin {
				continue
			}
			z := a[2] + (wb*(b[2]-a[2])+wc*(c[2]-a[2]))*invArea
			visit(y*width+x, z, wb*invArea, wc*invArea)
		}
	}
}
