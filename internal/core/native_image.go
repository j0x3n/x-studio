package core

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
)

type nativeImageKey struct{}

// EditImageNative requests the highest native resolution from local Codex.
// size is an aspect-ratio hint from the supported image formats, not a target
// pixel size. References and returned pixels are never resampled here.
func (a *Core) EditImageNative(ctx context.Context, prompt string, refs []image.Image, size string) ([]byte, error) {
	if !validImageSize(size) {
		return nil, fmt.Errorf("图片比例不正确")
	}
	if len(refs) == 0 || len(refs) > 3 {
		return nil, fmt.Errorf("图像编辑需要 1–3 张参考图")
	}
	for _, ref := range refs {
		if ref == nil || ref.Bounds().Empty() || int64(ref.Bounds().Dx())*int64(ref.Bounds().Dy()) > 40_000_000 {
			return nil, fmt.Errorf("参考图无效或像素超限")
		}
	}
	if HasExplicitImageProvider(ctx) && ctxImageProvider(ctx) != "codex" {
		p, err := a.ResolveImageProvider(ctx)
		if err != nil {
			return nil, err
		}
		switch p.Protocol {
		case "gemini":
			return a.geminiImage(ctx, p, prompt, size, refs, nil, true)
		case "openai":
			return a.openAIImageNative(ctx, p, prompt, size, refs)
		}
	}
	return a.localCodexImage(context.WithValue(ctx, nativeImageKey{}, true), prompt, size, refs, nil)
}

func validateNativeImageResponse(data []byte, size string) ([]byte, string, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 40_000_000/config.Height || len(data) > 32<<20 {
		return nil, "", fmt.Errorf("图像回复不是有效的 PNG 或大小超限")
	}
	returned := fmt.Sprintf("%dx%d", config.Width, config.Height)
	var width, height int
	_, _ = fmt.Sscanf(size, "%dx%d", &width, &height)
	if min(config.Width, config.Height)*10 < min(width, height)*9 {
		return nil, returned, fmt.Errorf("图像服务返回的分辨率过低：%d×%d，请重试", config.Width, config.Height)
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		return nil, returned, fmt.Errorf("图像服务返回的 PNG 已损坏")
	}
	return data, returned, nil
}
