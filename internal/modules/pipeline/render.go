package pipeline

import (
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

func ChromePath(configured string) string {
	if configured != "" {
		return configured
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome", "msedge"} {
		if p, e := exec.LookPath(name); e == nil {
			return p
		}
	}
	for _, p := range []string{`C:\Program Files\Google\Chrome\Application\chrome.exe`, `C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`, filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"), `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`} {
		if st, e := os.Stat(p); e == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func isGreen(r, g, b uint32) bool { // ImageMagick -fuzz 2% in RGB distance.
	return float64(r>>8)*float64(r>>8)+math.Pow(float64(g>>8)-255, 2)+float64(b>>8)*float64(b>>8) <= math.Pow(.02*255*math.Sqrt(3), 2)
}
func TrimGreen(src image.Image) image.Image {
	b := src.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := src.At(x, y).RGBA()
			if !isGreen(r, g, bl) {
				minX = min(minX, x)
				minY = min(minY, y)
				maxX = max(maxX, x+1)
				maxY = max(maxY, y+1)
			}
		}
	}
	if minX >= maxX || minY >= maxY {
		return nil
	}
	rect := image.Rect(minX, minY, maxX, maxY)
	dst := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			dst.Set(x, y, src.At(x+rect.Min.X, y+rect.Min.Y))
		}
	}
	return dst
}
func DetailSlices(src image.Image) []image.Image {
	trim := TrimGreen(src)
	if trim == nil {
		return nil
	}
	b := trim.Bounds()
	parts := (b.Dy() + 1499) / 1500
	ph := (b.Dy() + parts - 1) / parts
	out := []image.Image{}
	for y := 0; y < b.Dy(); y += ph {
		rect := image.Rect(0, y, b.Dx(), min(b.Dy(), y+ph))
		d := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
		for dy := 0; dy < rect.Dy(); dy++ {
			for x := 0; x < rect.Dx(); x++ {
				d.Set(x, dy, trim.At(x, y+dy))
			}
		}
		out = append(out, d)
	}
	return out
}
