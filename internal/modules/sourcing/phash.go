package sourcing

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"math/bits"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"
	"xstudio/internal/imaging"
)

var (
	reXHSNoteStrict = regexp.MustCompile(`xiaohongshu\.com/(?:explore|discovery/item|search_result)/([0-9a-f]{24})`)
	reXHSNoteAny    = regexp.MustCompile(`/([0-9a-f]{24})(?:$|[/?#])`)
)

var trackingQueryExact = map[string]bool{
	"fbclid":       true,
	"gclid":        true,
	"spm":          true,
	"scm":          true,
	"ref":          true,
	"variant":      true,
	"xhsshare":     true,
	"app_platform": true,
	"app_version":  true,
	"apptime":      true,
	"shpxid":       true,
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1.0
	}
	px := math.Pi * x
	return math.Sin(px) / px
}

func lanczos3Weight(x float64) float64 {
	if x <= -3.0 || x >= 3.0 {
		return 0.0
	}
	return sinc(x) * sinc(x/3.0)
}

func clampByte(v float64) uint8 {
	r := math.Round(v)
	if r < 0 {
		return 0
	}
	if r > 255 {
		return 255
	}
	return uint8(r)
}

func toPillowGray(im image.Image) ([]uint8, int, int) {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]uint8, w*h)
	// Pillow convert("L"): (R*19595 + G*38470 + B*7471 + 0x8000) >> 16，基于 8-bit 非预乘 RGB。
	for y := 0; y < h; y++ {
		row := out[y*w:]
		for x := 0; x < w; x++ {
			c := im.At(b.Min.X+x, b.Min.Y+y)
			switch v := c.(type) {
			case interface{ RGBA() (uint32, uint32, uint32, uint32) }:
				// 如果是 NRGBA 直接取通道；否则从 16-bit 预乘色还原 8-bit RGB。
				r16, g16, b16, a16 := v.RGBA()
				var r, g, bl uint32
				if a16 == 0 {
					r, g, bl = 0, 0, 0
				} else if a16 == 0xffff {
					r, g, bl = r16>>8, g16>>8, b16>>8
				} else {
					r = min(255, (r16*255+a16/2)/a16)
					g = min(255, (g16*255+a16/2)/a16)
					bl = min(255, (b16*255+a16/2)/a16)
				}
				row[x] = uint8((r*19595 + g*38470 + bl*7471 + 0x8000) >> 16)
			}
		}
	}
	return out, w, h
}

type filterTap struct {
	xmin    int
	weights []float64
}

func buildLanczos3Taps(inSize, outSize int) []filterTap {
	scale := float64(inSize) / float64(outSize)
	filterScale := max(1.0, scale)
	support := 3.0 * filterScale
	ss := 1.0 / filterScale

	taps := make([]filterTap, outSize)
	for xx := 0; xx < outSize; xx++ {
		center := (float64(xx) + 0.5) * scale
		xmin := int(center - support + 0.5)
		if xmin < 0 {
			xmin = 0
		}
		xmax := int(center + support + 0.5)
		if xmax > inSize {
			xmax = inSize
		}
		n := xmax - xmin
		ws := make([]float64, n)
		ww := 0.0
		for i := 0; i < n; i++ {
			w := lanczos3Weight((float64(i+xmin) - center + 0.5) * ss)
			ws[i] = w
			ww += w
		}
		if ww != 0 {
			inv := 1.0 / ww
			for i := range ws {
				ws[i] *= inv
			}
		}
		taps[xx] = filterTap{xmin: xmin, weights: ws}
	}
	return taps
}

func resizeGrayLanczos3(src []uint8, inW, inH, outW, outH int) []uint8 {
	if inW == outW && inH == outH {
		cp := make([]uint8, len(src))
		copy(cp, src)
		return cp
	}
	// 先水平缩放并裁剪到 uint8（与 Pillow "L" 两遍重采样行为一致）。
	hTaps := buildLanczos3Taps(inW, outW)
	mid := make([]uint8, outW*inH)
	for y := 0; y < inH; y++ {
		sRow := src[y*inW:]
		dRow := mid[y*outW:]
		for x := 0; x < outW; x++ {
			tap := hTaps[x]
			sum := 0.0
			for i, w := range tap.weights {
				sum += float64(sRow[tap.xmin+i]) * w
			}
			dRow[x] = clampByte(sum)
		}
	}
	// 再垂直缩放。
	vTaps := buildLanczos3Taps(inH, outH)
	dst := make([]uint8, outW*outH)
	for y := 0; y < outH; y++ {
		tap := vTaps[y]
		dRow := dst[y*outW:]
		for x := 0; x < outW; x++ {
			sum := 0.0
			for i, w := range tap.weights {
				sum += float64(mid[(tap.xmin+i)*outW+x]) * w
			}
			dRow[x] = clampByte(sum)
		}
	}
	return dst
}

// ComputePerceptualHashes 计算与 Python Pillow dedup_candidates.py 对齐的 dHash(9x8) 与 aHash(8x8)。
func ComputePerceptualHashes(im image.Image) (string, string) {
	gray, w, h := toPillowGray(im)
	if w < 1 || h < 1 {
		return "", ""
	}
	// dHash: 9x8
	pxD := resizeGrayLanczos3(gray, w, h, 9, 8)
	var dBits uint64
	for row := 0; row < 8; row++ {
		base := row * 9
		for col := 0; col < 8; col++ {
			dBits <<= 1
			if pxD[base+col] > pxD[base+col+1] {
				dBits |= 1
			}
		}
	}
	// aHash: 8x8
	pxA := resizeGrayLanczos3(gray, w, h, 8, 8)
	sum := 0
	for _, v := range pxA {
		sum += int(v)
	}
	avg := float64(sum) / 64.0
	var aBits uint64
	for _, v := range pxA {
		aBits <<= 1
		if float64(v) >= avg {
			aBits |= 1
		}
	}
	return fmt.Sprintf("%016x", dBits), fmt.Sprintf("%016x", aBits)
}

// ComputePerceptualHashesFromBytes 解码图片字节、纠正 JPEG EXIF 方向并计算 dHash 与 aHash。
func ComputePerceptualHashesFromBytes(raw []byte) (string, string, error) {
	if len(raw) == 0 {
		return "", "", fmt.Errorf("图片内容为空")
	}
	mime := http.DetectContentType(raw)
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", "", err
	}
	if mime == "image/jpeg" {
		ex := imaging.ReadExif(raw)
		if ex.Orientation > 1 {
			im = imaging.Geometry(im, ex.Orientation, 0, nil)
		}
	}
	dh, ah := ComputePerceptualHashes(im)
	return dh, ah, nil
}

// HammingHex 计算两个 16 位十六进制感知哈希的汉明距离。
func HammingHex(h1, h2 string) int {
	v1, err1 := strconv.ParseUint(strings.TrimSpace(h1), 16, 64)
	v2, err2 := strconv.ParseUint(strings.TrimSpace(h2), 16, 64)
	if err1 != nil || err2 != nil {
		return 64
	}
	return bits.OnesCount64(v1 ^ v2)
}

// ExtractXHSNoteID 从小红书 URL 中提取 24 位小写十六进制笔记 ID。
func ExtractXHSNoteID(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if s == "" || !strings.Contains(strings.ToLower(s), "xiaohongshu.com") {
		return ""
	}
	if m := reXHSNoteStrict.FindStringSubmatch(strings.ToLower(s)); len(m) == 2 {
		return m[1]
	}
	if m := reXHSNoteAny.FindStringSubmatch(strings.ToLower(s)); len(m) == 2 {
		return m[1]
	}
	return ""
}

// NormalizeSourceURL 归一化来源链接并提取小红书 note_id。
func NormalizeSourceURL(rawURL string) (string, string) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return "", ""
	}
	if nid := ExtractXHSNoteID(raw); nid != "" {
		return "xhs:" + nid, nid
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		s := strings.SplitN(raw, "?", 2)[0]
		s = strings.SplitN(s, "#", 2)[0]
		return strings.TrimRight(strings.ToLower(s), "/"), ""
	}
	host := strings.ToLower(u.Host)
	host = strings.TrimPrefix(host, "www.")
	path := strings.TrimRight(u.Path, "/")
	q := u.Query()
	keptKeys := make([]string, 0, len(q))
	kept := url.Values{}
	for k, vs := range q {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || strings.HasPrefix(lk, "utm_") || strings.HasPrefix(lk, "xsec_") || strings.HasPrefix(lk, "share_") || trackingQueryExact[lk] {
			continue
		}
		keptKeys = append(keptKeys, k)
		kept[k] = vs
	}
	sort.Strings(keptKeys)
	out := &url.URL{
		Scheme: "https",
		Host:   host,
		Path:   path,
	}
	if len(keptKeys) > 0 {
		var parts []string
		for _, k := range keptKeys {
			vs := append([]string(nil), kept[k]...)
			sort.Strings(vs)
			for _, v := range vs {
				parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
			}
		}
		out.RawQuery = strings.Join(parts, "&")
	}
	return out.String(), ""
}

// DetectChannel 根据域名识别选品渠道（xhs / jp / kr / cn）。
func DetectChannel(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case strings.Contains(h, "xiaohongshu.com"), strings.Contains(h, "xhslink.com"):
		return "xhs"
	case strings.HasSuffix(h, ".jp"),
		strings.Contains(h, "creema."),
		strings.Contains(h, "minne."),
		strings.Contains(h, "ripsalis."),
		strings.Contains(h, "maaya"),
		strings.Contains(h, "larica."),
		strings.Contains(h, "stellarhollywood"),
		strings.Contains(h, "eteweb"),
		strings.Contains(h, "jouete"),
		strings.Contains(h, "agete."),
		strings.Contains(h, "nojess"),
		strings.Contains(h, "hirotaka"),
		strings.Contains(h, "artidaoud"),
		strings.Contains(h, "lesbonbon"):
		return "jp"
	case strings.HasSuffix(h, ".kr"),
		strings.Contains(h, "29cm."),
		strings.Contains(h, "wconcept."),
		strings.Contains(h, "musinsa."),
		strings.Contains(h, "tatiana"),
		strings.Contains(h, "roaju"),
		strings.Contains(h, "engbrox"),
		strings.Contains(h, "numbering"),
		strings.Contains(h, "wingbling"),
		strings.Contains(h, "hanna543"),
		strings.Contains(h, "stonehenge"),
		strings.Contains(h, "didierdubot"):
		return "kr"
	case strings.Contains(h, "taobao.com"),
		strings.Contains(h, "tmall.com"),
		strings.Contains(h, "1688.com"),
		strings.Contains(h, "douyin.com"),
		strings.Contains(h, "iesdouyin.com"),
		strings.Contains(h, "dewu.com"),
		strings.Contains(h, "poizon.com"),
		strings.Contains(h, "weibo.com"),
		strings.Contains(h, "jd.com"),
		strings.Contains(h, "tb.cn"):
		return "cn"
	default:
		return ""
	}
}
