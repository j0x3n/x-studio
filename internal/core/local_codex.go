package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
	"xstudio/internal/localcodex"

	xdraw "golang.org/x/image/draw"
)

type LocalCodexStatus struct {
	Configured bool   `json:"configured"`
	Available  bool   `json:"available"`
	Message    string `json:"message"`
}

func (a *Core) LocalCodexStatus(ctx context.Context) LocalCodexStatus {
	status := LocalCodexStatus{Configured: a.Cfg.LocalCodexURL != "" && a.Cfg.LocalCodexToken != "", Message: "未配置本机 Codex 桥接"}
	if !status.Configured {
		return status
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(a.Cfg.LocalCodexURL, "/")+"/health", nil)
	if e != nil {
		status.Message = "本机 Codex 桥接地址不正确"
		return status
	}
	req.Header.Set("Authorization", "Bearer "+a.Cfg.LocalCodexToken)
	res, e := a.Client.Do(req)
	if e != nil {
		status.Message = "本机 Codex 桥接暂不可用，请稍后重试"
		return status
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		status.Available = true
		status.Message = "本机 Codex 可用"
	case http.StatusUnauthorized, http.StatusForbidden:
		status.Message = "本机 Codex 桥接认证失败，请检查连接配置"
	case http.StatusServiceUnavailable:
		status.Message = "本机 Codex 登录状态不可用，请检查本机 Codex CLI 登录后重试"
	default:
		status.Message = "本机 Codex 桥接检查失败，请稍后重试"
	}
	return status
}
func (a *Core) localCodexRequest(ctx context.Context, path string, request localcodex.Request) (localcodex.Response, error) {
	var out localcodex.Response
	if a.Cfg.LocalCodexURL == "" || a.Cfg.LocalCodexToken == "" {
		return out, fmt.Errorf("未配置本机 Codex 桥接")
	}
	data, e := json.Marshal(request)
	if e != nil {
		return out, fmt.Errorf("准备本机 Codex 请求失败")
	}
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(a.Cfg.LocalCodexURL, "/")+path, bytes.NewReader(data))
	if e != nil {
		return out, fmt.Errorf("本机 Codex 桥接地址不正确")
	}
	req.Header.Set("Authorization", "Bearer "+a.Cfg.LocalCodexToken)
	req.Header.Set("Content-Type", "application/json")
	client := *a.Client
	client.Timeout = 0
	res, e := client.Do(req)
	if e != nil {
		return out, fmt.Errorf("本机 Codex 请求失败或超时，请检查桥接服务")
	}
	defer res.Body.Close()
	body, e := io.ReadAll(io.LimitReader(res.Body, (64<<20)+1))
	if e != nil || len(body) > 64<<20 {
		return out, fmt.Errorf("本机 Codex 回复读取失败或过大")
	}
	if res.StatusCode != 200 { // Never relay arbitrary bridge/CLI output or credentials.
		if res.StatusCode == 429 {
			return out, fmt.Errorf("本机 Codex 正忙，请稍后重试")
		}
		return out, fmt.Errorf("本机 Codex 执行失败（HTTP %d），请检查桥接服务及登录状态", res.StatusCode)
	}
	if json.Unmarshal(body, &out) != nil {
		return out, fmt.Errorf("本机 Codex 回复格式不正确")
	}
	return out, nil
}
func (a *Core) LocalCodexJSON(ctx context.Context, prompt string, content any, out any) error {
	return a.LocalCodexVisionJSON(ctx, prompt, content, nil, out)
}

func (a *Core) LocalCodexVisionJSON(ctx context.Context, prompt string, content any, refs []image.Image, out any) error {
	if len(refs) > 8 {
		return fmt.Errorf("参考图最多 8 张")
	}
	data, e := json.Marshal(content)
	if e != nil {
		return fmt.Errorf("准备 AI 请求资料失败")
	}
	request := localcodex.Request{Prompt: prompt, Content: data}
	for _, ref := range refs {
		if ref == nil || ref.Bounds().Empty() || int64(ref.Bounds().Dx())*int64(ref.Bounds().Dy()) > 40000000 {
			return fmt.Errorf("参考图无效或过大")
		}
		var b bytes.Buffer
		if png.Encode(&b, ref) != nil || b.Len() > 32<<20 {
			return fmt.Errorf("参考图编码失败或过大")
		}
		request.References = append(request.References, base64.StdEncoding.EncodeToString(b.Bytes()))
	}
	model := a.Cfg.LocalCodexModel
	if model == "" {
		model = "gpt-6-sol"
	}
	finish, e := a.beginUsage(ctx, "text", "codex:"+model)
	if e != nil {
		return e
	}
	charged := false
	defer func() {
		if !charged {
			_ = finish(false)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	response, e := a.localCodexRequest(ctx, "/v1/json", request)
	if e != nil {
		return e
	}
	var intermediate any
	if json.Unmarshal(response.JSON, &intermediate) != nil {
		return fmt.Errorf("本机 Codex 未返回有效 JSON")
	}
	data, _ = json.Marshal(intermediate)
	if json.Unmarshal(data, out) != nil {
		return fmt.Errorf("本机 Codex 返回的结果格式不正确")
	}
	charged = true
	return finish(true)
}
func (a *Core) UsesLocalCodexImages() bool {
	return a.DefaultImageProviderRef() == "codex"
}
func (a *Core) localCodexImage(ctx context.Context, prompt, size string, refs []image.Image, mask image.Image) ([]byte, error) {
	native, _ := ctx.Value(nativeImageKey{}).(bool)
	request := localcodex.Request{Prompt: prompt, Size: size, NativeResolution: native}
	if mask != nil {
		var b bytes.Buffer
		if png.Encode(&b, mask) != nil {
			return nil, fmt.Errorf("遮罩编码失败")
		}
		request.Mask = base64.StdEncoding.EncodeToString(b.Bytes())
	}
	for _, ref := range refs {
		var b bytes.Buffer
		if png.Encode(&b, ref) != nil {
			return nil, fmt.Errorf("参考图编码失败")
		}
		limit := 32 << 20
		if native {
			limit = 64 << 20
		}
		if b.Len() > limit {
			return nil, fmt.Errorf("参考图文件过大")
		}
		request.References = append(request.References, base64.StdEncoding.EncodeToString(b.Bytes()))
	}
	model := "codex:" + a.Cfg.LocalCodexModel
	if a.Cfg.LocalCodexModel == "" {
		model = "codex:gpt-6-sol"
	}
	finish, e := a.beginUsage(ctx, "image", model)
	if e != nil {
		return nil, e
	}
	charged := false
	defer func() {
		if !charged {
			_ = finish(false)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	response, e := a.localCodexRequest(ctx, "/v1/image", request)
	if e != nil {
		return nil, e
	}
	data, e := base64.StdEncoding.DecodeString(response.PNG)
	if e != nil {
		return nil, fmt.Errorf("本机 Codex 图片编码不正确")
	}
	var returned string
	if native {
		data, returned, e = validateNativeImageResponse(data, size)
	} else {
		data, returned, e = normalizeImageResponse(ctx, data, size)
	}
	if e != nil {
		return nil, e
	}
	if mask != nil {
		data, e = restoreMaskedImage(data, refs[0], mask, size)
		if e != nil {
			return nil, e
		}
	}
	charged = true
	if e = finish(true); e != nil {
		return nil, e
	}
	if info, _ := ctx.Value(imageInfoKey{}).(*ImageInfo); info != nil {
		*info = ImageInfo{Model: model, Returned: returned}
	}
	return data, nil
}

// Restore protected pixels locally: the native image tool only accepts visual references.
func restoreMaskedImage(generated []byte, original, mask image.Image, size string) ([]byte, error) {
	result, err := png.Decode(bytes.NewReader(generated))
	if err != nil {
		return nil, fmt.Errorf("本机 Codex 图片解码失败")
	}
	canvas := image.NewNRGBA(result.Bounds())
	draw.Draw(canvas, canvas.Bounds(), result, result.Bounds().Min, draw.Src)
	original, mask = FitToSize(original, size), fitEditMask(mask, result.Bounds().Dx(), result.Bounds().Dy())
	for y := 0; y < canvas.Bounds().Dy(); y++ {
		for x := 0; x < canvas.Bounds().Dx(); x++ {
			_, _, _, alpha := mask.At(mask.Bounds().Min.X+x, mask.Bounds().Min.Y+y).RGBA()
			if alpha == 0 {
				continue
			}
			from := color.NRGBAModel.Convert(original.At(original.Bounds().Min.X+x, original.Bounds().Min.Y+y)).(color.NRGBA)
			to := canvas.NRGBAAt(x, y)
			blend := func(a, b uint8) uint8 { return uint8((uint32(a)*alpha + uint32(b)*(65535-alpha) + 32767) / 65535) }
			canvas.SetNRGBA(x, y, color.NRGBA{R: blend(from.R, to.R), G: blend(from.G, to.G), B: blend(from.B, to.B), A: blend(from.A, to.A)})
		}
	}
	var encoded bytes.Buffer
	if png.Encode(&encoded, canvas) != nil {
		return nil, fmt.Errorf("遮罩图片编码失败")
	}
	return encoded.Bytes(), nil
}

func fitEditMask(mask image.Image, width, height int) image.Image {
	if mask.Bounds().Size() == image.Pt(width, height) {
		return mask
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.NRGBA{A: 255}), image.Point{}, draw.Src)
	scale := math.Min(float64(width)/float64(mask.Bounds().Dx()), float64(height)/float64(mask.Bounds().Dy()))
	w, h := max(1, int(math.Round(float64(mask.Bounds().Dx())*scale))), max(1, int(math.Round(float64(mask.Bounds().Dy())*scale)))
	left, top := (width-w)/2, (height-h)/2
	xdraw.CatmullRom.Scale(canvas, image.Rect(left, top, left+w, top+h), mask, mask.Bounds(), draw.Src, nil)
	return canvas
}
