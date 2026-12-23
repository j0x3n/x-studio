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
	"net/url"
	"strings"
	"time"
)

func geminiDo(ctx context.Context, client *http.Client, baseURL, apiKey, method, path string, body []byte) (*http.Response, error) {
	target := NormalizeGeminiBaseURL(baseURL) + path
	makeReq := func(useBearer bool) (*http.Request, error) {
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
		if err != nil {
			return nil, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if useBearer {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		} else {
			req.Header.Set("x-goog-api-key", apiKey)
		}
		return req, nil
	}
	req, err := makeReq(false)
	if err != nil {
		return nil, fmt.Errorf("Gemini 接口地址不正确")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized && !IsGeminiGoogleHost(baseURL) {
		res.Body.Close()
		retryReq, reqErr := makeReq(true)
		if reqErr != nil {
			return nil, fmt.Errorf("Gemini 接口地址不正确")
		}
		return client.Do(retryReq)
	}
	return res, nil
}

func geminiContentParts(content any, refs []image.Image) ([]Object, error) {
	if len(refs) > 0 {
		if len(refs) > 8 {
			return nil, fmt.Errorf("参考图最多 8 张")
		}
		text := ""
		if s, ok := content.(string); ok {
			text = s
		} else {
			raw, err := json.Marshal(content)
			if err != nil {
				return nil, fmt.Errorf("准备 AI 请求资料失败")
			}
			text = string(raw)
		}
		parts := []Object{{"text": text}}
		for i, ref := range refs {
			if ref == nil || ref.Bounds().Empty() || int64(ref.Bounds().Dx())*int64(ref.Bounds().Dy()) > 40_000_000 {
				return nil, fmt.Errorf("参考图无效或过大")
			}
			var buf bytes.Buffer
			if png.Encode(&buf, ref) != nil || buf.Len() > 32<<20 {
				return nil, fmt.Errorf("参考图编码失败或过大")
			}
			parts = append(parts,
				Object{"text": fmt.Sprintf("[参考图 %d]", i+1)},
				Object{"inlineData": Object{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(buf.Bytes())}},
			)
		}
		return parts, nil
	}
	if s, ok := content.(string); ok {
		return []Object{{"text": s}}, nil
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, fmt.Errorf("准备 AI 请求资料失败")
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		var first struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(arr[0], &first) == nil && (first.Type == "text" || first.Type == "image_url") {
			parts := make([]Object, 0, len(arr))
			for _, item := range arr {
				var v struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				}
				if json.Unmarshal(item, &v) != nil {
					return nil, fmt.Errorf("AI 请求内容格式不正确")
				}
				switch v.Type {
				case "text":
					parts = append(parts, Object{"text": v.Text})
				case "image_url":
					mime, encoded, ok := parseDataImageURL(v.ImageURL.URL)
					if !ok {
						return nil, fmt.Errorf("参考图必须是有效的 JPEG、PNG 或 WebP 数据")
					}
					parts = append(parts, Object{"inlineData": Object{"mimeType": mime, "data": encoded}})
				default:
					return nil, fmt.Errorf("AI 请求内容格式不正确")
				}
			}
			return parts, nil
		}
	}
	return []Object{{"text": string(raw)}}, nil
}

func parseDataImageURL(raw string) (string, string, bool) {
	header, encoded, ok := strings.Cut(strings.TrimSpace(raw), ",")
	if !ok {
		return "", "", false
	}
	var mime string
	switch header {
	case "data:image/png;base64":
		mime = "image/png"
	case "data:image/jpeg;base64":
		mime = "image/jpeg"
	case "data:image/webp;base64":
		mime = "image/webp"
	default:
		return "", "", false
	}
	if encoded == "" || len(encoded) > base64.StdEncoding.EncodedLen(32<<20) {
		return "", "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(decoded) == 0 || len(decoded) > 32<<20 {
		return "", "", false
	}
	return mime, encoded, true
}

func (a *Core) geminiJSON(ctx context.Context, p ResolvedProvider, model, prompt string, content any, refs []image.Image, out any) error {
	if p.APIKey == "" {
		return fmt.Errorf("当前 AI 渠道缺少 API Key")
	}
	model = TrimGeminiModelPrefix(model)
	if model == "" {
		return fmt.Errorf("当前 AI 渠道未配置文本模型")
	}
	parts, err := geminiContentParts(content, refs)
	if err != nil {
		return err
	}
	payload := Object{
		"systemInstruction": Object{"parts": []Object{{"text": prompt + "\n只返回合法 JSON，不要解释。"}}},
		"contents":          []Object{{"role": "user", "parts": parts}},
		"generationConfig":  Object{"responseMimeType": "application/json"},
	}
	bodyBytes := []byte(JS(payload))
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
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return fmt.Errorf("AI 任务已取消")
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		raw, e := func() (string, error) {
			res, err := geminiDo(attemptCtx, a.Client, p.BaseURL, p.APIKey, "POST", "/models/"+url.PathEscape(model)+":generateContent", bodyBytes)
			if err != nil {
				return "", fmt.Errorf("AI 请求失败或超时")
			}
			defer res.Body.Close()
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				return "", fmt.Errorf("AI 服务返回 HTTP %d", res.StatusCode)
			}
			b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
			if err != nil {
				return "", fmt.Errorf("读取 AI 回复失败")
			}
			var response struct {
				Candidates []struct {
					Content struct {
						Parts []struct {
							Text    string `json:"text"`
							Thought bool   `json:"thought"`
						} `json:"parts"`
					} `json:"content"`
				} `json:"candidates"`
			}
			if json.Unmarshal(b, &response) != nil || len(response.Candidates) == 0 {
				return "", fmt.Errorf("AI 回复没有有效 candidates")
			}
			nonThought := make([]string, 0, len(response.Candidates[0].Content.Parts))
			allText := make([]string, 0, len(response.Candidates[0].Content.Parts))
			for _, part := range response.Candidates[0].Content.Parts {
				if strings.TrimSpace(part.Text) == "" {
					continue
				}
				allText = append(allText, part.Text)
				if !part.Thought {
					nonThought = append(nonThought, part.Text)
				}
			}
			chosen := nonThought
			if len(chosen) == 0 {
				chosen = allText
			}
			if len(chosen) == 0 {
				return "", fmt.Errorf("AI 回复没有有效文本")
			}
			return strings.Join(chosen, "\n"), nil
		}()
		cancel()
		if e == nil {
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

func geminiAspectRatio(size string) string {
	switch size {
	case "1024x1536":
		return "2:3"
	case "1536x1024":
		return "3:2"
	default:
		return "1:1"
	}
}

func geminiImageSize(model, configured string, _ bool) string {
	if configured != "" {
		return configured
	}
	if strings.Contains(strings.ToLower(model), "2.5") {
		return ""
	}
	return "2K"
}

type geminiInlinePart struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

func geminiImageOnce(ctx context.Context, client *http.Client, p ResolvedProvider, model, prompt, size string, refs []image.Image, mask image.Image, native bool) ([]byte, error) {
	model = TrimGeminiModelPrefix(model)
	effectivePrompt := prompt
	if mask != nil {
		effectivePrompt += "\nThe LAST reference is an alpha edit mask, not scene content. Transparent pixels indicate the editable region; opaque pixels must retain the original first reference. Do not depict the mask itself. The application will restore protected pixels after generation."
	}
	parts := []Object{{"text": effectivePrompt}}
	refLimit := 32 << 20
	if native {
		refLimit = 64 << 20
	}
	for _, ref := range refs {
		var buf bytes.Buffer
		if png.Encode(&buf, ref) != nil || buf.Len() > refLimit {
			return nil, fmt.Errorf("参考图编码失败或过大")
		}
		parts = append(parts, Object{"inlineData": Object{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(buf.Bytes())}})
	}
	if mask != nil {
		var buf bytes.Buffer
		if png.Encode(&buf, mask) != nil || buf.Len() > refLimit {
			return nil, fmt.Errorf("遮罩编码失败或过大")
		}
		parts = append(parts, Object{"inlineData": Object{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(buf.Bytes())}})
	}
	imageConfig := Object{"aspectRatio": geminiAspectRatio(size)}
	if imgSize := geminiImageSize(model, p.ImageSize, native); imgSize != "" {
		imageConfig["imageSize"] = imgSize
	}
	payload := Object{
		"contents": []Object{{"role": "user", "parts": parts}},
		"generationConfig": Object{
			"responseModalities": []string{"TEXT", "IMAGE"},
			"imageConfig":        imageConfig,
		},
	}
	res, err := geminiDo(ctx, client, p.BaseURL, p.APIKey, "POST", "/models/"+url.PathEscape(model)+":generateContent", []byte(JS(payload)))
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
		Candidates []struct {
			Content struct {
				Parts []struct {
					Thought     bool              `json:"thought"`
					InlineData  *geminiInlinePart `json:"inlineData"`
					InlineSnake *geminiInlinePart `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(b, &response) != nil || len(response.Candidates) == 0 {
		return nil, fmt.Errorf("图像服务没有返回有效图像")
	}
	var nonThoughtData, anyData string
	for _, candidate := range response.Candidates {
		for _, part := range candidate.Content.Parts {
			inline := part.InlineData
			if inline == nil || inline.Data == "" {
				inline = part.InlineSnake
			}
			if inline == nil || strings.TrimSpace(inline.Data) == "" {
				continue
			}
			anyData = inline.Data
			if !part.Thought {
				nonThoughtData = inline.Data
			}
		}
	}
	chosen := nonThoughtData
	if chosen == "" {
		chosen = anyData
	}
	if chosen == "" {
		return nil, fmt.Errorf("图像服务没有返回 inlineData 图片")
	}
	decoded, err := decodeBase64ImageField(chosen)
	if err != nil {
		return nil, fmt.Errorf("图像回复的 base64 不正确")
	}
	return ensurePNGBytes(decoded)
}

func (a *Core) geminiImage(ctx context.Context, p ResolvedProvider, prompt, size string, refs []image.Image, mask image.Image, native bool) ([]byte, error) {
	if p.APIKey == "" {
		return nil, fmt.Errorf("当前 AI 渠道缺少 API Key")
	}
	primary, alternate := a.ImageModels(ctx)
	primary, alternate = TrimGeminiModelPrefix(primary), TrimGeminiModelPrefix(alternate)
	if primary == "" {
		return nil, fmt.Errorf("未配置生图模型，请在渠道设置中填写生图模型（如 gemini-nano-banana-3）")
	}
	client := *a.Client
	client.Timeout = a.Cfg.ImageTimeout
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		model := primary
		if attempt > 0 && alternate != "" {
			model = alternate
		}
		finish, err := a.beginUsage(ctx, "image", model)
		if err != nil {
			return nil, err
		}
		requestCtx, cancel := context.WithTimeout(ctx, a.Cfg.ImageTimeout)
		returned := ""
		data, err := geminiImageOnce(requestCtx, &client, p, model, prompt, size, refs, mask, native)
		if err == nil {
			if native {
				data, returned, err = validateNativeImageResponse(data, size)
			} else {
				data, returned, err = normalizeImageResponse(ctx, data, size)
			}
			if err == nil && mask != nil {
				data, err = restoreMaskedImage(data, refs[0], mask, size)
			}
		}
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
