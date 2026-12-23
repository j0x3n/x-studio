package geometry

import (
	"fmt"
	"image"
	"math"
)

// RenderStructure draws a neutral geometry reference at the same framing as
// Render. Depth shading separates parallel surfaces such as a tray's rim and
// floor, which can have identical lighting in the white model.
func RenderStructure(instances []Instance, camera Camera, width, height int) (*image.Gray, error) {
	if width <= 0 || height <= 0 || width > maxRenderSize || height > maxRenderSize {
		return nil, fmt.Errorf("模型预览宽、高须在 1–%d 像素之间", maxRenderSize)
	}
	if err := validateRenderCamera(instances, camera); err != nil {
		return nil, err
	}
	img := image.NewGray(image.Rect(0, 0, width, height))
	depth := make([]float64, len(img.Pix))
	projection := newProjector(camera, width, height)
	for index, instance := range instances {
		mesh, err := buildInstance(instance, index)
		if err != nil {
			return nil, err
		}
		screen := projectInstance(mesh, instance, projection)
		for _, tri := range mesh.Triangles {
			a, b, c := screen[tri[0]], screen[tri[2]], screen[tri[1]]
			area := edge(a, b, c[0], c[1])
			if area <= 1e-12 {
				continue
			}
			p, q, r := mesh.Vertices[tri[0]], mesh.Vertices[tri[1]], mesh.Vertices[tri[2]]
			shade := litColor([3]uint8{235, 235, 235}, cross(sub(q, p), sub(r, p)))[0]
			walkTriangle(width, height, a, b, c, area, func(i int, z, _, _ float64) {
				if img.Pix[i] == 0 || z > depth[i] {
					depth[i], img.Pix[i] = z, shade
				}
			})
		}
	}

	farthest, nearest := math.Inf(1), math.Inf(-1)
	for i, shade := range img.Pix {
		if shade != 0 {
			farthest, nearest = min(farthest, depth[i]), max(nearest, depth[i])
		}
	}
	// Do not amplify floating point noise on a flat face viewed head on.
	depthSpan := max(nearest-farthest, 0.02*camera.SpanCM)
	for i, shade := range img.Pix {
		if shade == 0 {
			img.Pix[i] = 247
			continue
		}
		img.Pix[i] -= uint8(math.Round(72 * (nearest - depth[i]) / depthSpan))
	}
	return img, nil
}
