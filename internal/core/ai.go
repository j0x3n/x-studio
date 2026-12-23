package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"time"
)

func stripFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
	}
	return strings.TrimSpace(s)
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func (a *Core) SafeAIError(s string) string {
	return ScrubSecrets(s, a.cachedSecrets()...)
}

func contentHasImages(content any) bool {
	raw, err := json.Marshal(content)
	if err != nil {
		return false
	}
	var parts []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return false
	}
	for _, p := range parts {
		if p.Type == "image_url" {
			return true
		}
	}
	return false
}

func extractOpenAIMessageText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if p.Text != "" {
				out = append(out, p.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	return ""
}

func openAIContentWithRefs(content any, refs []image.Image) (any, error) {
	if len(refs) == 0 {
		if s, ok := content.(string); ok {
			return s, nil
		}
		return JS(content), nil
	}
	if len(refs) > 8 {
		return nil, fmt.Errorf("参考图最多 8 张")
	}
	text := ""
	if s, ok := content.(string); ok {
		text = s
	} else {
		text = JS(content)
	}
	parts := []Object{{"type": "text", "text": text}}
	for i, ref := range refs {
		if ref == nil || ref.Bounds().Empty() || int64(ref.Bounds().Dx())*int64(ref.Bounds().Dy()) > 40_000_000 {
			return nil, fmt.Errorf("参考图无效或过大")
		}
		var buf bytes.Buffer
		if png.Encode(&buf, ref) != nil || buf.Len() > 32<<20 {
			return nil, fmt.Errorf("参考图编码失败或过大")
		}
		parts = append(parts,
			Object{"type": "text", "text": fmt.Sprintf("[参考图 %d]", i+1)},
			Object{"type": "image_url", "image_url": Object{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}},
		)
	}
	return parts, nil
}

func (a *Core) selectTextModel(ctx context.Context, p ResolvedProvider, fallback string, hasImages bool) (string, error) {
	if p.Ref == "api" {
		m := a.Model(Actor(ctx).Feature, fallback)
		if m == "" {
			return "", fmt.Errorf("未配置 AI 模型，请设置 AI_MODEL_VISION / AI_MODEL_TEXT")
		}
		return m, nil
	}
	if hasImages && strings.TrimSpace(p.VisionModel) != "" {
		return strings.TrimSpace(p.VisionModel), nil
	}
	if strings.TrimSpace(p.TextModel) != "" {
		return strings.TrimSpace(p.TextModel), nil
	}
	if strings.TrimSpace(p.VisionModel) != "" {
		return strings.TrimSpace(p.VisionModel), nil
	}
	return "", fmt.Errorf("当前 AI 渠道未配置文本模型")
}

func (a *Core) AIJSON(ctx context.Context, model, prompt string, content any, out any) error {
	p, err := a.ResolveTextProvider(ctx)
	if err != nil {
		return err
	}
	if p.Protocol == "codex" {
		data, refs, err := localCodexContent(content)
		if err != nil {
			return err
		}
		return a.LocalCodexVisionJSON(ctx, prompt, data, refs, out)
	}
	effectiveModel, err := a.selectTextModel(ctx, p, model, contentHasImages(content))
	if err != nil {
		return err
	}
	if p.Protocol == "gemini" {
		return a.geminiJSON(ctx, p, effectiveModel, prompt, content, nil, out)
	}
	return a.openAIJSON(ctx, p, effectiveModel, prompt, content, out)
}

func (a *Core) VisionJSON(ctx context.Context, prompt string, content any, refs []image.Image, out any) error {
	p, err := a.ResolveTextProvider(ctx)
	if err != nil {
		return err
	}
	if p.Protocol == "codex" {
		return a.LocalCodexVisionJSON(ctx, prompt, content, refs, out)
	}
	fallback := a.Cfg.TextModel
	if len(refs) > 0 {
		fallback = a.Cfg.VisionModel
	}
	effectiveModel, err := a.selectTextModel(ctx, p, fallback, len(refs) > 0 || contentHasImages(content))
	if err != nil {
		return err
	}
	if p.Protocol == "gemini" {
		return a.geminiJSON(ctx, p, effectiveModel, prompt, content, refs, out)
	}
	userContent, err := openAIContentWithRefs(content, refs)
	if err != nil {
		return err
	}
	return a.openAIJSON(ctx, p, effectiveModel, prompt, userContent, out)
}

func (a *Core) openAIJSON(ctx context.Context, p ResolvedProvider, model, prompt string, content any, out any) error {
	if p.APIKey == "" {
		if p.Ref == "api" {
			return fmt.Errorf("未配置 AI_API_KEY，无法执行 AI 步骤")
		}
		return fmt.Errorf("当前 AI 渠道缺少 API Key")
	}
	if model == "" {
		return fmt.Errorf("未配置 AI 模型，请设置 AI_MODEL_VISION / AI_MODEL_TEXT")
	}
	finish, err := a.beginUsage(ctx, "text", model)
	if err != nil {
		return err
	}
	charged := false
	defer func() {
		if !charged {
			_ = finish(false)
		}
	}()
	request := Object{
		"model":           model,
		"messages":        []Object{{"role": "system", "content": prompt + "\n只返回合法 JSON，不要解释。"}, {"role": "user", "content": content}},
		"response_format": Object{"type": "json_object"},
	}
	if p.ReasoningEffort != "" {
		request["reasoning_effort"] = p.ReasoningEffort
	}
	body := JS(request)
	endpoint := NormalizeOpenAIBaseURL(p.BaseURL) + "/chat/completions"
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return fmt.Errorf("AI 任务已取消")
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		raw, e := func() (string, error) {
			req, e := http.NewRequestWithContext(attemptCtx, "POST", endpoint, strings.NewReader(body))
			if e != nil {
				return "", fmt.Errorf("AI 接口地址不正确")
			}
			req.Header.Set("Authorization", "Bearer "+p.APIKey)
			req.Header.Set("Content-Type", "application/json")
			res, e := a.Client.Do(req)
			if e != nil {
				return "", fmt.Errorf("AI 请求失败或超时")
			}
			defer res.Body.Close()
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				return "", fmt.Errorf("AI 服务返回 HTTP %d", res.StatusCode)
			}
			b, e := io.ReadAll(io.LimitReader(res.Body, 8<<20))
			if e != nil {
				return "", fmt.Errorf("读取 AI 回复失败")
			}
			var response struct {
				Choices []struct {
					Message struct {
						Content json.RawMessage `json:"content"`
					} `json:"message"`
				} `json:"choices"`
			}
			if json.Unmarshal(b, &response) != nil || len(response.Choices) == 0 {
				return "", fmt.Errorf("AI 回复没有有效 choices")
			}
			return extractOpenAIMessageText(response.Choices[0].Message.Content), nil
		}()
		cancel()
		if e == nil {
			// Decode into a fresh intermediate value before writing out. Failed
			// attempts must not leave partially decoded fields in the next attempt.
			var value any
			e = json.Unmarshal([]byte(stripFence(raw)), &value)
			if e == nil {
				b, _ := json.Marshal(value)
				e = json.Unmarshal(b, out)
			}
			if e == nil {
				charged = true
				return finish(true)
			}
			e = fmt.Errorf("AI JSON 解析失败，原始回复（前 500 字）：%s", firstRunes(a.SafeAIError(raw), 500))
		}
		last = e
	}
	return last
}
