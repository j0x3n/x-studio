package geometry

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"math"
	"reflect"
	"slices"
)

// TextureView is a color image of the mesh in its original local coordinates.
// Camera must have the same framing as the image. Only opaque pixels supply
// color. The mesh determines coverage independently of image alpha.
type TextureView struct {
	Image  image.Image
	Camera Camera
}

const (
	maxTextureViews  = 6
	maxTextureRaster = 1024
	// Allow all six views on each of the scene editor's twelve models while
	// bounding the combined visibility work, independent of source image size.
	maxTextureWork = 12 * maxTextureViews * maxTextureRaster * maxTextureRaster
)

func validateTextureViews(instances []Instance) error {
	pixels := 0
	for i, instance := range instances {
		if len(instance.Textures) > maxTextureViews {
			return fmt.Errorf("第 %d 个模型最多支持 %d 张材质图", i+1, maxTextureViews)
		}
		for j, view := range instance.Textures {
			value := reflect.ValueOf(view.Image)
			if view.Image == nil || (value.Kind() == reflect.Pointer && value.IsNil()) {
				return fmt.Errorf("第 %d 个模型的第 %d 张材质图为空", i+1, j+1)
			}
			bounds := view.Image.Bounds()
			w, h := bounds.Dx(), bounds.Dy()
			if !validNativeDimensions(w, h) {
				return fmt.Errorf("第 %d 个模型的第 %d 张材质图尺寸无效或像素总数超出范围", i+1, j+1)
			}
			if err := ValidateCamera(view.Camera); err != nil {
				return fmt.Errorf("第 %d 个模型的第 %d 张材质图：%w", i+1, j+1, err)
			}
			pixels += min(w, maxTextureRaster) * min(h, maxTextureRaster)
			if pixels > maxTextureWork {
				return fmt.Errorf("本次渲染的材质图可见性计算超出范围")
			}
		}
	}
	return nil
}

type textureCapture struct {
	image         image.Image
	origin        image.Point
	width, height int
	near          [3]float64
	vertices      [][3]float64
	// Zero marks background. Other entries store the visible triangle plus one.
	owners []uint16
	// Large references resolve visibility at original pixel centers with a
	// bounded triangle index instead of allocating one depth per source pixel.
	grid *textureGrid
}

func (c *textureCapture) ownerAt(x, y int) int {
	if c.grid != nil {
		return c.grid.ownerAt(x, y)
	}
	return int(c.owners[y*c.width+x]) - 1
}

func (c *textureCapture) pixelAt(x, y int) color.NRGBA {
	x, y = x+c.origin.X, y+c.origin.Y
	if img, ok := c.image.(*image.NRGBA); ok {
		return img.NRGBAAt(x, y)
	}
	return color.NRGBAModel.Convert(c.image.At(x, y)).(color.NRGBA)
}

// Scratch buffers can be reused when rendering the next instance. Triangle
// ownership is retained for each view, while depth is only needed during capture.
type textureWorkspace struct {
	owners []uint16
	depth  []float64
}

func (w *textureWorkspace) capture(mesh Mesh, views []TextureView) []textureCapture {
	totalPixels, largest := 0, 0
	for _, view := range views {
		bounds := view.Image.Bounds()
		if bounds.Dx() > maxTextureRaster || bounds.Dy() > maxTextureRaster {
			continue
		}
		pixels := bounds.Dx() * bounds.Dy()
		totalPixels += pixels
		largest = max(largest, pixels)
	}
	if len(w.owners) < totalPixels {
		w.owners = make([]uint16, totalPixels)
	} else {
		clear(w.owners[:totalPixels])
	}
	if len(w.depth) < largest {
		w.depth = make([]float64, largest)
	}
	captures := make([]textureCapture, 0, len(views))
	owners := w.owners
	for _, view := range views {
		bounds := view.Image.Bounds()
		width, height := bounds.Dx(), bounds.Dy()
		frame := newProjector(view.Camera, width, height)
		capture := textureCapture{
			image: view.Image, origin: bounds.Min, width: width, height: height, near: frame.near,
			vertices: make([][3]float64, len(mesh.Vertices)),
		}
		for i, v := range mesh.Vertices {
			capture.vertices[i] = frame.project(v)
		}
		if width > maxTextureRaster || height > maxTextureRaster {
			capture.grid = newTextureGrid(width, height, capture.vertices, mesh.Triangles)
			captures = append(captures, capture)
			continue
		}
		capture.owners, owners = owners[:width*height], owners[width*height:]
		for face, tri := range mesh.Triangles {
			a, b, c := capture.vertices[tri[0]], capture.vertices[tri[2]], capture.vertices[tri[1]]
			area := edge(a, b, c[0], c[1])
			if area <= 1e-12 {
				continue
			}
			walkTriangle(width, height, a, b, c, area, func(i int, z, _, _ float64) {
				if capture.owners[i] == 0 || z > w.depth[i] {
					capture.owners[i] = uint16(face + 1)
					w.depth[i] = z
				}
			})
		}
		captures = append(captures, capture)
	}
	return captures
}

type textureTriangle struct {
	a, b, c         [3]float64
	bounds          image.Rectangle
	margin, invArea float64
}

type textureGrid struct {
	columns        int
	scaleX, scaleY float64
	tiles          [][]uint16
	triangles      []textureTriangle
}

func newTextureGrid(width, height int, vertices [][3]float64, triangles [][3]int) *textureGrid {
	const maxGridSide = 64
	columns, rows := min(width, maxGridSide), min(height, maxGridSide)
	grid := &textureGrid{
		columns: columns, scaleX: float64(columns) / float64(width), scaleY: float64(rows) / float64(height),
		tiles: make([][]uint16, columns*rows), triangles: make([]textureTriangle, len(triangles)),
	}
	for face, tri := range triangles {
		a, b, c := vertices[tri[0]], vertices[tri[2]], vertices[tri[1]]
		area := edge(a, b, c[0], c[1])
		if area <= 1e-12 {
			continue
		}
		bounds := triangleBounds(width, height, a, b, c)
		if bounds.Empty() {
			continue
		}
		grid.triangles[face] = textureTriangle{a: a, b: b, c: c, bounds: bounds, margin: -area * 1e-12, invArea: 1 / area}
		left, right := grid.column(bounds.Min.X), grid.column(bounds.Max.X-1)
		top, bottom := grid.row(bounds.Min.Y), grid.row(bounds.Max.Y-1)
		for y := top; y <= bottom; y++ {
			for x := left; x <= right; x++ {
				i := y*columns + x
				grid.tiles[i] = append(grid.tiles[i], uint16(face))
			}
		}
	}
	return grid
}

func (g *textureGrid) column(x int) int { return int((float64(x) + 0.5) * g.scaleX) }
func (g *textureGrid) row(y int) int    { return int((float64(y) + 0.5) * g.scaleY) }

func (g *textureGrid) ownerAt(x, y int) int {
	px, py := float64(x)+0.5, float64(y)+0.5
	owner, depth := -1, 0.0
	for _, face := range g.tiles[g.row(y)*g.columns+g.column(x)] {
		t := &g.triangles[face]
		if !image.Pt(x, y).In(t.bounds) || edge(t.b, t.c, px, py) < t.margin {
			continue
		}
		wb, wc := edge(t.c, t.a, px, py), edge(t.a, t.b, px, py)
		if wb < t.margin || wc < t.margin {
			continue
		}
		z := t.a[2] + (wb*(t.b[2]-t.a[2])+wc*(t.c[2]-t.a[2]))*t.invArea
		if owner < 0 || z > depth {
			owner, depth = int(face), z
		}
	}
	return owner
}

type texturePlane struct {
	normal   [3]float64
	distance float64
}

func texturePlanes(mesh Mesh) []texturePlane {
	planes := make([]texturePlane, len(mesh.Triangles))
	for i, tri := range mesh.Triangles {
		a, b, c := mesh.Vertices[tri[0]], mesh.Vertices[tri[1]], mesh.Vertices[tri[2]]
		normal := cross(sub(b, a), sub(c, a))
		length := math.Sqrt(dot(normal, normal))
		for axis := range normal {
			normal[axis] /= length
		}
		planes[i] = texturePlane{normal: normal, distance: dot(normal, a)}
	}
	return planes
}

type textureCandidate struct {
	capture        *textureCapture
	facing         float64
	origin, db, dc [2]float64
}

func textureCandidates(captures []textureCapture, tri [3]int, normal [3]float64) []textureCandidate {
	var candidates []textureCandidate
	for i := range captures {
		capture := &captures[i]
		facing := dot(normal, capture.near)
		if facing <= 1e-9 {
			continue
		}
		// The output rasterizer walks each triangle in this same order. Its
		// barycentric coordinates project directly into the reference image.
		a, b, c := capture.vertices[tri[0]], capture.vertices[tri[2]], capture.vertices[tri[1]]
		candidates = append(candidates, textureCandidate{
			capture: capture, facing: facing,
			origin: [2]float64{a[0], a[1]},
			db:     [2]float64{b[0] - a[0], b[1] - a[1]},
			dc:     [2]float64{c[0] - a[0], c[1] - a[1]},
		})
	}
	// Prefer a face-on reference, using the supplied order for ties. Selection
	// depends only on the original surface and captures, never the output camera.
	slices.SortStableFunc(candidates, func(a, b textureCandidate) int { return cmp.Compare(b.facing, a.facing) })
	return candidates
}

func (c textureCandidate) sample(planes []texturePlane, face int, wb, wc float64) ([4]uint8, bool) {
	x := c.origin[0] + wb*c.db[0] + wc*c.dc[0]
	y := c.origin[1] + wb*c.db[1] + wc*c.dc[1]
	view := c.capture
	if x < 0 || y < 0 || x >= float64(view.width) || y >= float64(view.height) {
		return [4]uint8{}, false
	}
	// Bilinear filtering uses only opaque pixels owned by the same surface.
	// This prevents an occluding wall, another leg, or the transparent border
	// from bleeding into the reconstructed material.
	left, top := int(math.Floor(x-0.5)), int(math.Floor(y-0.5))
	fx, fy := x-0.5-float64(left), y-0.5-float64(top)
	xWeights, yWeights := [2]float64{1 - fx, fx}, [2]float64{1 - fy, fy}
	var rgb [3]float64
	var weight float64
	for dy, wy := range yWeights {
		py := top + dy
		if py < 0 || py >= view.height || wy == 0 {
			continue
		}
		for dx, wx := range xWeights {
			px := left + dx
			if px < 0 || px >= view.width || wx == 0 {
				continue
			}
			owner := view.ownerAt(px, py)
			if owner < 0 || (owner != face && !sameTexturePlane(planes[owner], planes[face])) {
				continue
			}
			pixel := view.pixelAt(px, py)
			if pixel.A != 255 {
				continue
			}
			w := wx * wy
			rgb[0] += float64(pixel.R) * w
			rgb[1] += float64(pixel.G) * w
			rgb[2] += float64(pixel.B) * w
			weight += w
		}
	}
	// A tiny sliver of coverage from a neighbor cannot color a hidden surface.
	if weight < 0.25 {
		return [4]uint8{}, false
	}
	return [4]uint8{
		uint8(math.Round(rgb[0] / weight)),
		uint8(math.Round(rgb[1] / weight)),
		uint8(math.Round(rgb[2] / weight)),
		255,
	}, true
}

func sameTexturePlane(a, b texturePlane) bool {
	// Adjacent triangles on a flat face share pixels across their diagonal.
	// Parallel faces at different depths must remain separate.
	const tolerance = 1e-8
	return math.Abs(a.distance-b.distance) <= tolerance &&
		math.Abs(a.normal[0]-b.normal[0]) <= tolerance &&
		math.Abs(a.normal[1]-b.normal[1]) <= tolerance &&
		math.Abs(a.normal[2]-b.normal[2]) <= tolerance
}
