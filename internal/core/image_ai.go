package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type imageModelKey struct{}
type imageInfoKey struct{}

type ImageInfo struct {
	Model    string
	Returned string // 服务原始返回尺寸；输出 PNG 可能已规范化为请求尺寸，不能用此字段校验最终图片。
	Fallback bool
}

func WithImageModel(ctx context.Context, model string) context.Context {
	return context.WithValue(ctx, imageModelKey{}, model)
}

func WithImageInfo(ctx context.Context, info *ImageInfo) context.Context {
	return context.WithValue(ctx, imageInfoKey{}, info)
}

func FitToSize(im image.Image, size string) image.Image {
	var width, height int
	if im == nil || !validImageSize(size) {
		return im
	}
	_, _ = fmt.Sscanf(size, "%dx%d", &width, &height)
	if im.Bounds().Size() == image.Pt(width, height) {
		return im
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.NRGBA{R: 128, G: 128, B: 128, A: 255}), image.Point{}, draw.Src)
	scale := math.Min(float64(width)/float64(im.Bounds().Dx()), float64(height)/float64(im.Bounds().Dy()))
	fitWidth := max(1, int(math.Round(float64(im.Bounds().Dx())*scale)))
	fitHeight := max(1, int(math.Round(float64(im.Bounds().Dy())*scale)))
	left, top := (width-fitWidth)/2, (height-fitHeight)/2
	draw.CatmullRom.Scale(canvas, image.Rect(left, top, left+fitWidth, top+fitHeight), im, im.Bounds(), draw.Over, nil)
	return canvas
}

func ImageSize(im image.Image) string {
	ratio := float64(im.Bounds().Dx()) / float64(im.Bounds().Dy())
	best := "1024x1024"
	distance := math.Inf(1)
	for _, s := range []struct {
		name  string
		ratio float64
	}{{"1024x1024", 1}, {"1024x1536", 2.0 / 3}, {"1536x1024", 1.5}} {
		d := math.Abs(ratio - s.ratio)
		if d < distance {
			best, distance = s.name, d
		}
	}
	return best
}

func decodeBase64ImageField(b64 string) ([]byte, error) {
	s := strings.TrimSpace(b64)
	if strings.HasPrefix(s, "data:") {
		if _, rest, ok := strings.Cut(s, ","); ok {
			s = strings.TrimSpace(rest)
		}
	}
	return base64.StdEncoding.DecodeString(s)
}

func ensurePNGBytes(decoded []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(decoded))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return nil, fmt.Errorf("图像回复不是有效的 PNG 或像素超限")
	}
	switch format {
	case "png":
		if _, err := png.Decode(bytes.NewReader(decoded)); err != nil {
			return nil, fmt.Errorf("图像服务返回的 PNG 已损坏")
		}
		return decoded, nil
	case "jpeg", "webp":
		im, _, err := image.Decode(bytes.NewReader(decoded))
		if err != nil {
			return nil, fmt.Errorf("图像服务返回的图片已损坏")
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			return nil, fmt.Errorf("图像回复编码失败")
		}
		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf("图像回复不是有效的 PNG 或像素超限")
	}
}

func useOpenAIImageQuality(p ResolvedProvider, model string) bool {
	return p.Ref == "api" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "gpt-image")
}

// EditImage sends only PNG references, never URLs or generated-image references
// supplied by a model. The image client has its own timeout (not the text 120s).
func (a *Core) EditImage(ctx context.Context, prompt string, refs []image.Image) ([]byte, error) {
	if len(refs) == 0 || refs[0] == nil {
		return nil, fmt.Errorf("图像编辑需要 1–3 张参考图")
	}
	return a.EditImageSize(ctx, prompt, refs, ImageSize(refs[0]))
}

// EditImageSize preserves reference order and uses an explicit output size.
func (a *Core) EditImageSize(ctx context.Context, prompt string, refs []image.Image, size string) ([]byte, error) {
	return a.EditImageMask(ctx, prompt, refs, nil, size)
}

func (a *Core) EditImageMask(ctx context.Context, prompt string, refs []image.Image, mask image.Image, size string) ([]byte, error) {
	if !validImageSize(size) {
		return nil, fmt.Errorf("图片尺寸不正确")
	}
	p, err := a.ResolveImageProvider(ctx)
	if err != nil {
		return nil, err
	}
	if p.Protocol != "codex" && p.APIKey == "" {
		if p.Ref == "api" {
			return nil, fmt.Errorf("未配置 AI_API_KEY，无法生成或高清化照片")
		}
		return nil, fmt.Errorf("当前 AI 渠道缺少 API Key")
	}
	if len(refs) == 0 || len(refs) > 3 {
		return nil, fmt.Errorf("图像编辑需要 1–3 张参考图")
	}
	for _, ref := range refs {
		if ref == nil {
			return nil, fmt.Errorf("参考图不能为空")
		}
	}
	if mask != nil && mask.Bounds().Size() != refs[0].Bounds().Size() {
		return nil, fmt.Errorf("mask 必须与第一张参考图同尺寸")
	}
	// 返回图的方向会跟着参考图走（任何一张横图都可能让竖版请求返回横图），所以每张参考都补边到目标尺寸；
	// 带 mask 时第一张必须和 mask 同尺寸，不动它
	refs = append([]image.Image(nil), refs...)
	for i := range refs {
		if i > 0 || mask == nil {
			refs[i] = FitToSize(refs[i], size)
		}
	}
	switch p.Protocol {
	case "codex":
		return a.localCodexImage(ctx, prompt, size, refs, mask)
	case "gemini":
		return a.geminiImage(ctx, p, prompt, size, refs, mask, false)
	default:
		return a.imageRequest(ctx, p, "/images/edits", size, false, func(model string) (string, []byte, error) {
			return imageEditBody(model, prompt, size, refs, mask, useOpenAIImageQuality(p, model))
		})
	}
}

func imageEditBody(model, prompt, size string, refs []image.Image, mask image.Image, useQuality bool) (string, []byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fields := []struct{ k, v string }{{"model", model}, {"prompt", prompt}, {"size", size}}
	if useQuality {
		fields = append(fields, struct{ k, v string }{"quality", "high"})
	} else {
		fields = append(fields, struct{ k, v string }{"response_format", "b64_json"})
	}
	for _, v := range fields {
		if err := mw.WriteField(v.k, v.v); err != nil {
			return "", nil, fmt.Errorf("准备图像编辑请求失败")
		}
	}
	for i, im := range refs {
		// 图像服务按每段的 Content-Type 判断格式，CreateFormFile 给的是 octet-stream 会被拒（HTTP 400）
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="reference-%d.png"`, i+1))
		h.Set("Content-Type", "image/png")
		part, err := mw.CreatePart(h)
		if err != nil {
			return "", nil, err
		}
		if err = png.Encode(part, im); err != nil {
			return "", nil, err
		}
	}
	if mask != nil {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", `form-data; name="mask"; filename="mask.png"`)
		header.Set("Content-Type", "image/png")
		part, err := mw.CreatePart(header)
		if err != nil {
			return "", nil, err
		}
		if err = png.Encode(part, mask); err != nil {
			return "", nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return "", nil, err
	}
	return mw.FormDataContentType(), body.Bytes(), nil
}

func validImageSize(size string) bool {
	return size == "1024x1024" || size == "1024x1536" || size == "1536x1024"
}

// GenerateImage uses the same provider, quota reservation and response checks as edits.
func (a *Core) GenerateImage(ctx context.Context, prompt, size string, styleRefs ...image.Image) ([]byte, error) {
	if len(styleRefs) > 0 {
		return a.EditImageSize(ctx, prompt, styleRefs, size)
	}
	if !validImageSize(size) {
		return nil, fmt.Errorf("图片尺寸不正确")
	}
	p, err := a.ResolveImageProvider(ctx)
	if err != nil {
		return nil, err
	}
	if p.Protocol != "codex" && p.APIKey == "" {
		if p.Ref == "api" {
			return nil, fmt.Errorf("未配置 AI_API_KEY，无法生成照片")
		}
		return nil, fmt.Errorf("当前 AI 渠道缺少 API Key")
	}
	switch p.Protocol {
	case "codex":
		return a.localCodexImage(ctx, prompt, size, nil, nil)
	case "gemini":
		return a.geminiImage(ctx, p, prompt, size, nil, nil, false)
	default:
		return a.imageRequest(ctx, p, "/images/generations", size, false, func(model string) (string, []byte, error) {
			req := Object{"model": model, "prompt": prompt, "size": size, "n": 1}
			if useOpenAIImageQuality(p, model) {
				req["quality"] = "high"
			} else {
				req["response_format"] = "b64_json"
			}
			return "application/json", []byte(JS(req)), nil
		})
	}
}

func (a *Core) openAIImageNative(ctx context.Context, p ResolvedProvider, prompt, size string, refs []image.Image) ([]byte, error) {
	if p.APIKey == "" {
		return nil, fmt.Errorf("当前 AI 渠道缺少 API Key")
	}
	return a.imageRequest(ctx, p, "/images/edits", size, true, func(model string) (string, []byte, error) {
		return imageEditBody(model, prompt, size, refs, nil, useOpenAIImageQuality(p, model))
	})
}

func openAIImageGenerateOnce(ctx context.Context, client *http.Client, p ResolvedProvider, model, prompt, size string) ([]byte, error) {
	reqObj := Object{"model": model, "prompt": prompt, "size": size, "n": 1}
	if useOpenAIImageQuality(p, model) {
		reqObj["quality"] = "high"
	} else {
		reqObj["response_format"] = "b64_json"
	}
	endpoint := NormalizeOpenAIBaseURL(p.BaseURL) + "/images/generations"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader([]byte(JS(reqObj))))
	if err != nil {
		return nil, fmt.Errorf("图像接口地址不正确")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("图像请求失败或超时")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("图像服务返回 HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, (128<<20)+1))
	if err != nil || len(b) > 128<<20 {
		return nil, fmt.Errorf("图像回复读取失败或过大")
	}
	var response struct {
		Data []struct {
			Base64 string `json:"b64_json"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &response) != nil || len(response.Data) != 1 || response.Data[0].Base64 == "" {
		return nil, fmt.Errorf("图像服务没有返回 data[0].b64_json")
	}
	decoded, err := decodeBase64ImageField(response.Data[0].Base64)
	if err != nil {
		return nil, fmt.Errorf("图像回复的 base64 不正确")
	}
	return ensurePNGBytes(decoded)
}

func (a *Core) imageRequest(ctx context.Context, p ResolvedProvider, endpoint, size string, native bool, build func(string) (string, []byte, error)) ([]byte, error) {
	primary, alternate := a.ImageModels(ctx)
	if strings.TrimSpace(primary) == "" {
		return nil, fmt.Errorf("未配置生图模型，请在渠道设置中填写生图模型")
	}
	client := *a.Client
	client.Timeout = a.Cfg.ImageTimeout
	urlStr := NormalizeOpenAIBaseURL(p.BaseURL) + endpoint
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		model := primary
		if attempt > 0 && alternate != "" {
			model = alternate
		}
		contentType, body, err := build(model)
		if err != nil {
			return nil, err
		}
		finish, err := a.beginUsage(ctx, "image", model)
		if err != nil {
			return nil, err
		}
		requestCtx, cancel := context.WithTimeout(ctx, a.Cfg.ImageTimeout)
		returned := ""
		data, err := func() ([]byte, error) {
			req, err := http.NewRequestWithContext(requestCtx, "POST", urlStr, bytes.NewReader(body))
			if err != nil {
				return nil, fmt.Errorf("图像接口地址不正确")
			}
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("Authorization", "Bearer "+p.APIKey)
			res, err := client.Do(req)
			if err != nil {
				return nil, fmt.Errorf("图像请求失败或超时")
			}
			defer res.Body.Close()
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				return nil, fmt.Errorf("图像服务返回 HTTP %d", res.StatusCode)
			}
			b, err := io.ReadAll(io.LimitReader(res.Body, (128<<20)+1))
			if err != nil || len(b) > 128<<20 {
				return nil, fmt.Errorf("图像回复读取失败或过大")
			}
			var response struct {
				Data []struct {
					Base64 string `json:"b64_json"`
				} `json:"data"`
			}
			if json.Unmarshal(b, &response) != nil || len(response.Data) != 1 || response.Data[0].Base64 == "" {
				return nil, fmt.Errorf("图像服务没有返回 data[0].b64_json")
			}
			decoded, err := decodeBase64ImageField(response.Data[0].Base64)
			if err != nil {
				return nil, fmt.Errorf("图像回复的 base64 不正确")
			}
			var normalizeErr error
			if native {
				decoded, normalizeErr = ensurePNGBytes(decoded)
				if normalizeErr == nil {
					decoded, returned, normalizeErr = validateNativeImageResponse(decoded, size)
				}
			} else {
				decoded, returned, normalizeErr = normalizeImageResponse(ctx, decoded, size)
			}
			return decoded, normalizeErr
		}()
		cancel()
		if err == nil {
			if e := finish(true); e != nil {
				return nil, e
			}
			if info, _ := ctx.Value(imageInfoKey{}).(*ImageInfo); info != nil {
				*info = ImageInfo{Model: model, Returned: returned, Fallback: model != primary}
			}
			return data, nil
		}
		_ = finish(false)
		last = err
	}
	return nil, last
}

func compatibleImageSize(width, height, returnedWidth, returnedHeight int) bool {
	if (width < height && returnedWidth > returnedHeight) || (width > height && returnedWidth < returnedHeight) || min(returnedWidth, returnedHeight)*10 < min(width, height)*9 {
		return false
	}
	difference := int64(returnedWidth)*int64(height) - int64(width)*int64(returnedHeight)
	if difference < 0 {
		difference = -difference
	}
	return difference*100 <= int64(width)*int64(returnedHeight)
}

func resizeImageOutput(source image.Image, width, height int) image.Image {
	scale := math.Max(float64(width)/float64(source.Bounds().Dx()), float64(height)/float64(source.Bounds().Dy()))
	scaledWidth := int(math.Ceil(float64(source.Bounds().Dx()) * scale))
	scaledHeight := int(math.Ceil(float64(source.Bounds().Dy()) * scale))
	left, top := (width-scaledWidth)/2, (height-scaledHeight)/2
	output := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(output, image.Rect(left, top, left+scaledWidth, top+scaledHeight), source, source.Bounds(), draw.Src, nil)
	return output
}

func canPadSquareProp(ctx context.Context, width, height, returnedWidth, returnedHeight int) bool {
	feature := Actor(ctx).Feature
	return (feature == "prop_generate" || feature == "prop_views") && width == 1024 && height == 1024 && returnedWidth >= 512 && returnedHeight >= 512
}

func padToSquareWithEdgeColor(source image.Image, size int) image.Image {
	bounds := source.Bounds()
	bg := edgeBackgroundColor(source)
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	scale := math.Min(float64(size)/float64(bounds.Dx()), float64(size)/float64(bounds.Dy()))
	fitWidth := max(1, int(math.Round(float64(bounds.Dx())*scale)))
	fitHeight := max(1, int(math.Round(float64(bounds.Dy())*scale)))
	left, top := (size-fitWidth)/2, (size-fitHeight)/2
	draw.CatmullRom.Scale(canvas, image.Rect(left, top, left+fitWidth, top+fitHeight), source, bounds, draw.Over, nil)
	return canvas
}

func edgeBackgroundColor(source image.Image) color.NRGBA {
	b := source.Bounds()
	if b.Empty() {
		return color.NRGBA{R: 232, G: 232, B: 232, A: 255}
	}
	points := [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
		{(b.Min.X + b.Max.X) / 2, b.Min.Y},
		{(b.Min.X + b.Max.X) / 2, b.Max.Y - 1},
		{b.Min.X, (b.Min.Y + b.Max.Y) / 2},
		{b.Max.X - 1, (b.Min.Y + b.Max.Y) / 2},
	}
	var sumR, sumG, sumB uint64
	for _, pt := range points {
		c := color.NRGBAModel.Convert(source.At(pt[0], pt[1])).(color.NRGBA)
		sumR += uint64(c.R)
		sumG += uint64(c.G)
		sumB += uint64(c.B)
	}
	n := uint64(len(points))
	return color.NRGBA{R: uint8(sumR / n), G: uint8(sumG / n), B: uint8(sumB / n), A: 255}
}

func normalizeImageResponse(ctx context.Context, decoded []byte, size string) ([]byte, string, error) {
	returned := ""
	pngBytes, err := ensurePNGBytes(decoded)
	if err != nil {
		return nil, returned, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, returned, fmt.Errorf("图像服务返回的 PNG 已损坏")
	}
	im, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, returned, fmt.Errorf("图像服务返回的 PNG 已损坏")
	}
	returned = fmt.Sprintf("%dx%d", cfg.Width, cfg.Height)
	if returned != size {
		var width, height int
		_, _ = fmt.Sscanf(size, "%dx%d", &width, &height)
		if compatibleImageSize(width, height, cfg.Width, cfg.Height) {
			normalized := resizeImageOutput(im, width, height)
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, normalized); err != nil {
				return nil, returned, fmt.Errorf("图像回复编码失败")
			}
			return encoded.Bytes(), returned, nil
		}
		if canPadSquareProp(ctx, width, height, cfg.Width, cfg.Height) {
			normalized := padToSquareWithEdgeColor(im, width)
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, normalized); err != nil {
				return nil, returned, fmt.Errorf("图像回复编码失败")
			}
			return encoded.Bytes(), returned, nil
		}
		return nil, returned, fmt.Errorf("图像服务返回的尺寸不对：请求 %s，返回 %d×%d", strings.ReplaceAll(size, "x", "×"), cfg.Width, cfg.Height)
	}
	return pngBytes, returned, nil
}
