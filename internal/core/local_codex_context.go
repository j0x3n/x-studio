package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
)

type localCodexContextKey struct{}
type textProviderContextKey struct{}
type imageProviderContextKey struct{}

// WithLocalCodex forces AI requests in this context to use the local bridge.
func WithLocalCodex(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, localCodexContextKey{}, true)
	ctx = context.WithValue(ctx, textProviderContextKey{}, "codex")
	return context.WithValue(ctx, imageProviderContextKey{}, "codex")
}

func WithAIProvider(ctx context.Context, ref string) context.Context {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ctx
	}
	ctx = WithTextProvider(ctx, ref)
	return WithImageProvider(ctx, ref)
}

func WithTextProvider(ctx context.Context, ref string) context.Context {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ctx
	}
	return context.WithValue(ctx, textProviderContextKey{}, ref)
}

func WithImageProvider(ctx context.Context, ref string) context.Context {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ctx
	}
	return context.WithValue(ctx, imageProviderContextKey{}, ref)
}

func HasExplicitTextProvider(ctx context.Context) bool {
	return ctxTextProvider(ctx) != ""
}

func HasExplicitImageProvider(ctx context.Context) bool {
	return ctxImageProvider(ctx) != ""
}

func ctxTextProvider(ctx context.Context) string {
	if v, _ := ctx.Value(textProviderContextKey{}).(string); strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if forced, _ := ctx.Value(localCodexContextKey{}).(bool); forced {
		return "codex"
	}
	return ""
}

func ctxImageProvider(ctx context.Context) string {
	if v, _ := ctx.Value(imageProviderContextKey{}).(string); strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if forced, _ := ctx.Value(localCodexContextKey{}).(bool); forced {
		return "codex"
	}
	return ""
}

func localCodexForced(ctx context.Context) bool {
	return ctxImageProvider(ctx) == "codex"
}

// localCodexContent preserves text and image order while removing image data from
// the JSON payload. Only embedded JPEG and PNG content is accepted.
func localCodexContent(content any) (any, []image.Image, error) {
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, nil, fmt.Errorf("准备 AI 请求资料失败")
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil || len(parts) == 0 {
		return content, nil, nil
	}
	var first struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(parts[0], &first) != nil || (first.Type != "text" && first.Type != "image_url") {
		return content, nil, nil
	}
	textParts := make([]string, 0, len(parts))
	refs := make([]image.Image, 0)
	for _, part := range parts {
		var v struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if json.Unmarshal(part, &v) != nil {
			return nil, nil, fmt.Errorf("AI 请求内容格式不正确")
		}
		switch v.Type {
		case "text":
			textParts = append(textParts, v.Text)
		case "image_url":
			if len(refs) >= 8 {
				return nil, nil, fmt.Errorf("参考图最多 8 张")
			}
			header, encoded, ok := strings.Cut(v.ImageURL.URL, ",")
			if !ok || (header != "data:image/jpeg;base64" && header != "data:image/png;base64") || len(encoded) > base64.StdEncoding.EncodedLen(32<<20) {
				return nil, nil, fmt.Errorf("参考图必须是有效的 JPEG 或 PNG 数据")
			}
			data, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return nil, nil, fmt.Errorf("参考图编码不正确")
			}
			cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40000000 || (header == "data:image/jpeg;base64" && format != "jpeg") || (header == "data:image/png;base64" && format != "png") {
				return nil, nil, fmt.Errorf("参考图无效或过大")
			}
			im, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, nil, fmt.Errorf("参考图解码失败")
			}
			refs = append(refs, im)
			textParts = append(textParts, fmt.Sprintf("[参考图 %d]", len(refs)))
		default:
			return nil, nil, fmt.Errorf("AI 请求内容格式不正确")
		}
	}
	return textParts, refs, nil
}
