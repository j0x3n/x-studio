// Package geometry builds and renders dimensioned prop meshes. World coordinates
// are centimeters, with X pointing right, Y toward the back, and Z upward.
package geometry

import (
	"fmt"
	"math"
	"strconv"
)

type Size struct {
	W float64 `json:"w"`
	D float64 `json:"d"`
	H float64 `json:"h"`
}

// Spec defines a prop's outside dimensions. A hinged box uses its closed
// dimensions, and LidAngle rotates the lid around its rear edge. RadiusCM
// rounds the vertical corners of rectangular outlines.
//
// With zero WallCM, tray and box walls are 10% of the smallest dimension.
// With zero TopCM, the tabletop is the smaller of 10% of the height and 8% of
// the shorter side. Zero LegCM uses 10% of that shorter side.
type Spec struct {
	Shape    string  `json:"shape"`
	SizeCM   Size    `json:"size_cm"`
	WallCM   float64 `json:"wall_cm"`
	RadiusCM float64 `json:"radius_cm"`
	LidAngle float64 `json:"lid_angle"`
	TopCM    float64 `json:"top_cm"`
	LegCM    float64 `json:"leg_cm"`
	Color    string  `json:"color"`
}

type Mesh struct {
	Vertices  [][3]float64 `json:"vertices"`
	Triangles [][3]int     `json:"triangles"`
}

const (
	// MinSizeCM and MaxSizeCM bound each outside dimension independently.
	MinSizeCM = 0.001
	MaxSizeCM = 10000.0
	minPartCM = 0.00001
)

func Validate(spec Spec) error {
	_, err := construction(spec)
	return err
}

// construction fills optional thicknesses without changing the outside size.
// A hinged box's height is its closed height, including the lid.
func construction(spec Spec) (Spec, error) {
	w, d, h := spec.SizeCM.W, spec.SizeCM.D, spec.SizeCM.H
	for _, length := range []float64{w, d, h} {
		if !finite(length) || length < MinSizeCM || length > MaxSizeCM {
			return spec, fmt.Errorf("宽、深、高须在 %g–%g 厘米之间", MinSizeCM, MaxSizeCM)
		}
	}
	for _, part := range []float64{spec.WallCM, spec.RadiusCM, spec.TopCM, spec.LegCM} {
		if !finite(part) || part < 0 || (part > 0 && part < minPartCM) {
			return spec, fmt.Errorf("厚度、圆角半径和腿宽须为 0 或至少 %g 厘米", minPartCM)
		}
	}
	if !finite(spec.LidAngle) || spec.LidAngle < 0 || spec.LidAngle > 180 {
		return spec, fmt.Errorf("开盖角度须在 0–180 度之间")
	}
	if _, err := modelColor(spec.Color); err != nil {
		return spec, err
	}
	if spec.Shape != "hinged_box" && spec.LidAngle != 0 {
		return spec, fmt.Errorf("只有翻盖盒可以设置开盖角度")
	}
	if spec.Shape != "tray" && spec.Shape != "hinged_box" && spec.WallCM != 0 {
		return spec, fmt.Errorf("只有托盘和翻盖盒可以设置壁厚")
	}
	if spec.Shape != "table" && (spec.TopCM != 0 || spec.LegCM != 0) {
		return spec, fmt.Errorf("只有桌子可以设置桌面厚度和桌腿宽度")
	}
	shortSide := math.Min(w, d)
	if spec.RadiusCM > shortSide/2 {
		return spec, fmt.Errorf("圆角半径不能超过宽、深中较小值的一半")
	}
	switch spec.Shape {
	case "box", "platform":
	case "cylinder":
		if spec.RadiusCM != 0 {
			return spec, fmt.Errorf("圆柱直径由宽、深确定")
		}
	case "tray", "hinged_box":
		if spec.WallCM == 0 {
			spec.WallCM = math.Min(shortSide, h) * 0.10
		}
		interiorHeight := h - spec.WallCM
		if spec.Shape == "hinged_box" {
			interiorHeight -= spec.WallCM
		}
		if shortSide-2*spec.WallCM < minPartCM || interiorHeight < minPartCM {
			return spec, fmt.Errorf("壁厚过大，需保留盒内空间")
		}
	case "table":
		if spec.TopCM == 0 {
			spec.TopCM = math.Min(h*0.10, shortSide*0.08)
		}
		if spec.LegCM == 0 {
			spec.LegCM = shortSide * 0.10
		}
		if h-spec.TopCM < minPartCM {
			return spec, fmt.Errorf("桌面厚度过大，需保留桌腿高度")
		}
		if shortSide-2*(tableInset(spec)+spec.LegCM) < minPartCM {
			return spec, fmt.Errorf("桌腿过宽，需保留桌腿间距")
		}
	default:
		return spec, fmt.Errorf("不支持的道具形状")
	}
	return spec, nil
}

func modelColor(hex string) ([3]uint8, error) {
	if hex == "" {
		return [3]uint8{255, 255, 255}, nil
	}
	if len(hex) == 7 && hex[0] == '#' {
		if n, err := strconv.ParseUint(hex[1:], 16, 24); err == nil {
			return [3]uint8{uint8(n >> 16), uint8(n >> 8), uint8(n)}, nil
		}
	}
	return [3]uint8{}, fmt.Errorf("颜色须使用 #RRGGBB 格式")
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func Build(spec Spec) (Mesh, error) {
	spec, err := construction(spec)
	if err != nil {
		return Mesh{}, err
	}
	w, d, h := spec.SizeCM.W, spec.SizeCM.D, spec.SizeCM.H
	r := spec.RadiusCM
	var mesh Mesh
	switch spec.Shape {
	case "box", "platform":
		mesh.solid(rectangle(w, d, r, r > 0), 0, h)
	case "cylinder":
		outline := make([][2]float64, 64)
		for i := range outline {
			sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(len(outline)))
			outline[i] = [2]float64{w / 2 * cos, d / 2 * sin}
		}
		mesh.solid(outline, 0, h)
	case "tray", "hinged_box":
		wall := spec.WallCM
		outer := rectangle(w, d, r, r > 0)
		inner := rectangle(w-2*wall, d-2*wall, math.Max(0, r-wall), r > 0)
		if spec.Shape == "tray" {
			mesh.tray(outer, inner, wall, h)
			break
		}
		hingeY, hingeZ := d/2, h-wall
		mesh.tray(outer, inner, wall, hingeZ)
		first := len(mesh.Vertices)
		mesh.solid(outer, hingeZ, h)
		sin, cos := math.Sincos(radians(spec.LidAngle))
		for i := first; i < len(mesh.Vertices); i++ {
			v := &mesh.Vertices[i]
			y, z := v[1]-hingeY, v[2]-hingeZ
			v[1], v[2] = hingeY+y*cos+z*sin, hingeZ-y*sin+z*cos
		}
	case "table":
		top := h - spec.TopCM
		mesh.solid(rectangle(w, d, r, r > 0), top, h)
		leg, inset := spec.LegCM, tableInset(spec)
		for _, x := range []float64{-1, 1} {
			for _, y := range []float64{-1, 1} {
				outline := rectangle(leg, leg, 0, false)
				for i := range outline {
					outline[i][0] += x * (w/2 - inset - leg/2)
					outline[i][1] += y * (d/2 - inset - leg/2)
				}
				mesh.solid(outline, 0, top)
			}
		}
	}
	return mesh, nil
}

func tableInset(spec Spec) float64 {
	// Keep each square leg's outer corner within the rounded tabletop outline.
	return math.Max(math.Min(spec.SizeCM.W, spec.SizeCM.D)*0.045, spec.RadiusCM*(1-math.Sqrt2/2))
}

// rectangle returns a counterclockwise outline. An inset ring uses the same
// sampling as its outer ring, even when its corners become sharp.
func rectangle(w, d, radius float64, rounded bool) [][2]float64 {
	corners := [][2]float64{{1, 1}, {-1, 1}, {-1, -1}, {1, -1}}
	if !rounded {
		for i, corner := range corners {
			corners[i] = [2]float64{corner[0] * w / 2, corner[1] * d / 2}
		}
		return corners
	}
	const segments = 8
	points := make([][2]float64, 0, len(corners)*(segments+1))
	for i, corner := range corners {
		x, y := corner[0]*(w/2-radius), corner[1]*(d/2-radius)
		for j := 0; j <= segments; j++ {
			sin, cos := math.Sincos(math.Pi / 2 * (float64(i) + float64(j)/segments))
			points = append(points, [2]float64{x + radius*cos, y + radius*sin})
		}
	}
	return points
}

func (m *Mesh) solid(outline [][2]float64, bottom, top float64) {
	lower := m.ring(outline, bottom)
	upper := m.ring(outline, top)
	count := len(outline)
	m.join(lower, upper, count, false)
	m.cap(lower, count, false)
	m.cap(upper, count, true)
}

func (m *Mesh) tray(outer, inner [][2]float64, floor, top float64) {
	count := len(outer)
	base := m.ring(outer, 0)
	outerRim := m.ring(outer, top)
	innerRim := m.ring(inner, top)
	innerFloor := m.ring(inner, floor)
	m.join(base, outerRim, count, false)
	m.join(outerRim, innerRim, count, false)
	m.join(innerFloor, innerRim, count, true)
	m.cap(base, count, false)
	m.cap(innerFloor, count, true)
}

func (m *Mesh) ring(outline [][2]float64, z float64) int {
	start := len(m.Vertices)
	for _, point := range outline {
		m.Vertices = append(m.Vertices, [3]float64{point[0], point[1], z})
	}
	return start
}

func (m *Mesh) join(a, b, count int, reverse bool) {
	for i := range count {
		j := (i + 1) % count
		m.triangle(a+i, a+j, b+j, reverse)
		m.triangle(a+i, b+j, b+i, reverse)
	}
}

func (m *Mesh) cap(start, count int, up bool) {
	center := [3]float64{0, 0, m.Vertices[start][2]}
	for _, v := range m.Vertices[start : start+count] {
		for axis := range 2 {
			center[axis] += v[axis] / float64(count)
		}
	}
	c := len(m.Vertices)
	m.Vertices = append(m.Vertices, center)
	for i := range count {
		m.triangle(c, start+i, start+(i+1)%count, !up)
	}
}

func (m *Mesh) triangle(a, b, c int, reverse bool) {
	p, q, r := m.Vertices[a], m.Vertices[b], m.Vertices[c]
	if cross(sub(q, p), sub(r, p)) == ([3]float64{}) {
		return
	}
	if reverse {
		b, c = c, b
	}
	m.Triangles = append(m.Triangles, [3]int{a, b, c})
}

func sub(a, b [3]float64) [3]float64 {
	return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]}
}

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
