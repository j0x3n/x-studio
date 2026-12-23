package sourcing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"xstudio/internal/imaging"
)

const (
	MaxWebPSide    = 2048
	MaxImagePixels = 40_000_000
	WebPQuality    = 82
)

var heicBrands = map[string]bool{
	"heic": true, "heix": true, "hevc": true, "hevx": true,
	"heim": true, "heis": true, "mif1": true, "msf1": true,
}

func isHEIC(raw []byte) bool {
	if len(raw) < 12 || !bytes.Equal(raw[4:8], []byte("ftyp")) {
		return false
	}
	brand := strings.ToLower(string(raw[8:12]))
	return heicBrands[brand]
}

func isValidWebP(raw []byte) bool {
	return len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP"))
}

func findFFmpeg() (string, error) {
	if p := strings.TrimSpace(os.Getenv("FFMPEG")); p != "" {
		return p, nil
	}
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", errors.New("未找到 ffmpeg，无法进行 WebP 编码")
	}
	return p, nil
}

// EncodeWebP2K 校验图片格式、纠 EXIF 方向、将长边封顶 2048px（不放大）并编码为 WebP。
func EncodeWebP2K(raw []byte) ([]byte, int, int, error) {
	if len(raw) == 0 {
		return nil, 0, 0, errors.New("图片内容为空")
	}
	if isHEIC(raw) {
		return encodeHEICToWebP(raw)
	}
	mime := http.DetectContentType(raw)
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, 0, 0, fmt.Errorf("不支持的图片格式：%s（仅支持 JPG / PNG / WebP / HEIC）", mime)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, 0, 0, errors.New("图片损坏或无法解析尺寸")
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return nil, 0, 0, errors.New("图片像素超过 4000 万上限")
	}
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("解码图片失败：%w", err)
	}
	var oriented *image.NRGBA
	if mime == "image/jpeg" {
		ex := imaging.ReadExif(raw)
		oriented = imaging.Geometry(im, ex.Orientation, 0, nil)
	} else {
		b := im.Bounds()
		oriented = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(oriented, oriented.Bounds(), im, b.Min, draw.Src)
	}
	scaled := scaleDown2K(oriented)
	w, h := scaled.Bounds().Dx(), scaled.Bounds().Dy()
	out, err := encodeRGBAToWebP(scaled, w, h)
	if err != nil {
		return nil, 0, 0, err
	}
	return out, w, h, nil
}

func scaleDown2K(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := max(w, h)
	if longest <= MaxWebPSide {
		return src
	}
	scale := float64(MaxWebPSide) / float64(longest)
	nw := max(1, int(math.Round(float64(w)*scale)))
	nh := max(1, int(math.Round(float64(h)*scale)))
	// 确保缩放后长边绝不超过 2048px。
	if nw > MaxWebPSide {
		nw = MaxWebPSide
	}
	if nh > MaxWebPSide {
		nh = MaxWebPSide
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func encodeRGBAToWebP(img *image.NRGBA, w, h int) ([]byte, error) {
	ffmpeg, err := findFFmpeg()
	if err != nil {
		return nil, err
	}
	// 部分 Linux 版 ffmpeg 向不可寻址 pipe:1 输出 WebP 时无法回写 RIFF 长度并会把 4 字节误追加到文件尾，
	// 因此统一写入可寻址临时文件再读回。
	outTmp, err := os.CreateTemp("", "sourcing-webp-*.webp")
	if err != nil {
		return nil, err
	}
	outPath := outTmp.Name()
	_ = outTmp.Close()
	defer os.Remove(outPath)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h),
		"-i", "pipe:0",
		"-frames:v", "1",
		"-c:v", "libwebp",
		"-quality", fmt.Sprintf("%d", WebPQuality),
		"-compression_level", "5",
		"-preset", "default",
		outPath,
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.Stdin = bytes.NewReader(tightRGBA(img, w, h))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("WebP 编码失败：%v（%s）", err, strings.TrimSpace(stderr.String()))
	}
	out, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("读取 WebP 输出失败：%w", err)
	}
	if !isValidWebP(out) {
		return nil, errors.New("WebP 编码输出无效")
	}
	return out, nil
}

func tightRGBA(img *image.NRGBA, w, h int) []byte {
	rowBytes := w * 4
	if img.Stride == rowBytes && len(img.Pix) >= h*rowBytes {
		return img.Pix[:h*rowBytes]
	}
	buf := make([]byte, h*rowBytes)
	for y := 0; y < h; y++ {
		copy(buf[y*rowBytes:(y+1)*rowBytes], img.Pix[y*img.Stride:y*img.Stride+rowBytes])
	}
	return buf
}

func encodeHEICToWebP(raw []byte) ([]byte, int, int, error) {
	ffmpeg, err := findFFmpeg()
	if err != nil {
		return nil, 0, 0, err
	}
	tmp, err := os.CreateTemp("", "sourcing-heic-*.heic")
	if err != nil {
		return nil, 0, 0, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return nil, 0, 0, err
	}
	if err := tmp.Close(); err != nil {
		return nil, 0, 0, err
	}
	outTmp, err := os.CreateTemp("", "sourcing-heic-out-*.webp")
	if err != nil {
		return nil, 0, 0, err
	}
	outPath := outTmp.Name()
	_ = outTmp.Close()
	defer os.Remove(outPath)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", tmpPath,
		"-vf", fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", MaxWebPSide, MaxWebPSide),
		"-frames:v", "1",
		"-c:v", "libwebp",
		"-quality", fmt.Sprintf("%d", WebPQuality),
		"-compression_level", "5",
		"-preset", "default",
		outPath,
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, 0, 0, fmt.Errorf("HEIC 转 WebP 失败：%v（%s）", err, strings.TrimSpace(stderr.String()))
	}
	out, err := os.ReadFile(outPath)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("读取 HEIC 转 WebP 输出失败：%w", err)
	}
	if !isValidWebP(out) {
		return nil, 0, 0, errors.New("HEIC 转 WebP 输出无效")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, 0, 0, errors.New("无法读取转码后的 WebP 尺寸")
	}
	return out, cfg.Width, cfg.Height, nil
}
