package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (a *Core) TestAIEndpoint(ctx context.Context, ep AIEndpoint, mode string) (result AIEndpointTestResult) {
	started := time.Now()
	defer func() {
		result.LatencyMS = time.Since(started).Milliseconds()
		secrets := append(a.cachedSecrets(), ep.APIKey)
		result.Message = ScrubSecrets(result.Message, secrets...)
	}()
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = "ping"
	}
	if mode != "ping" && mode != "image" {
		return AIEndpointTestResult{OK: false, Message: "测试模式必须是 ping 或 image"}
	}
	if strings.TrimSpace(ep.BaseURL) == "" {
		return AIEndpointTestResult{OK: false, Message: "请填写接口地址（Base URL）"}
	}
	if strings.TrimSpace(ep.APIKey) == "" {
		return AIEndpointTestResult{OK: false, Message: "请填写 API Key"}
	}
	p := ResolvedProvider{
		Ref:             ProviderRef(ep.ID),
		Protocol:        ep.Protocol,
		Name:            ep.Name,
		BaseURL:         ep.BaseURL,
		APIKey:          ep.APIKey,
		TextModel:       ep.TextModel,
		VisionModel:     ep.VisionModel,
		ImageModel:      ep.ImageModel,
		ImageAltModel:   ep.ImageAltModel,
		ImageSize:       ep.ImageSize,
		ReasoningEffort: ep.ReasoningEffort,
	}
	if mode == "image" {
		if strings.TrimSpace(ep.ImageModel) == "" {
			return AIEndpointTestResult{OK: false, Message: "请先填写生图模型（例如 gemini-nano-banana-3）"}
		}
		testCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		client := *a.Client
		client.Timeout = 90 * time.Second
		prompt := "A minimal white ceramic cube on a clean light grey studio surface, soft natural daylight, product photography"
		var data []byte
		var err error
		if ep.Protocol == "gemini" {
			data, err = geminiImageOnce(testCtx, &client, p, TrimGeminiModelPrefix(ep.ImageModel), prompt, "1024x1024", nil, nil, false)
		} else {
			data, err = openAIImageGenerateOnce(testCtx, &client, p, ep.ImageModel, prompt, "1024x1024")
		}
		if err != nil {
			return AIEndpointTestResult{OK: false, Message: err.Error()}
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return AIEndpointTestResult{OK: false, Message: "生图测试返回的图片无法解码"}
		}
		return AIEndpointTestResult{
			OK:        true,
			ImageSize: fmt.Sprintf("%dx%d", cfg.Width, cfg.Height),
			Message:   fmt.Sprintf("生图测试成功（返回 %d×%d）", cfg.Width, cfg.Height),
		}
	}

	testCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client := *a.Client
	client.Timeout = 20 * time.Second
	if ep.Protocol == "gemini" {
		return testGeminiPing(testCtx, &client, ep)
	}
	return testOpenAIPing(testCtx, &client, ep)
}

func testOpenAIPing(ctx context.Context, client *http.Client, ep AIEndpoint) AIEndpointTestResult {
	base := NormalizeOpenAIBaseURL(ep.BaseURL)
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/models", nil)
	if err != nil {
		return AIEndpointTestResult{OK: false, Message: "接口地址不正确"}
	}
	req.Header.Set("Authorization", "Bearer "+ep.APIKey)
	res, err := client.Do(req)
	if err != nil {
		return AIEndpointTestResult{OK: false, Message: "连接失败或超时"}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if err != nil {
			return AIEndpointTestResult{OK: false, Message: "读取模型列表失败"}
		}
		var payload struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &payload) != nil {
			return AIEndpointTestResult{OK: false, Message: "模型列表格式不正确"}
		}
		models := uniqueModelIDs(len(payload.Data), func(i int) string { return payload.Data[i].ID })
		return AIEndpointTestResult{
			OK:      true,
			Models:  models,
			Message: fmt.Sprintf("连接成功，已读取 %d 个可用模型", len(models)),
		}
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("认证失败（HTTP %d），请检查 API Key", res.StatusCode)}
	}
	if (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed || res.StatusCode == http.StatusNotImplemented) && strings.TrimSpace(ep.TextModel) != "" {
		body := JS(Object{"model": ep.TextModel, "messages": []Object{{"role": "user", "content": "Reply OK"}}, "max_tokens": 16})
		req2, err := http.NewRequestWithContext(ctx, "POST", base+"/chat/completions", strings.NewReader(body))
		if err != nil {
			return AIEndpointTestResult{OK: false, Message: "接口地址不正确"}
		}
		req2.Header.Set("Authorization", "Bearer "+ep.APIKey)
		req2.Header.Set("Content-Type", "application/json")
		res2, err := client.Do(req2)
		if err != nil {
			return AIEndpointTestResult{OK: false, Message: "连接失败或超时"}
		}
		defer res2.Body.Close()
		if res2.StatusCode >= 200 && res2.StatusCode < 300 {
			return AIEndpointTestResult{OK: true, Message: fmt.Sprintf("连接成功（模型 %s 可用）", ep.TextModel)}
		}
		if res2.StatusCode == http.StatusUnauthorized || res2.StatusCode == http.StatusForbidden {
			return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("认证失败（HTTP %d），请检查 API Key", res2.StatusCode)}
		}
		return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("连接失败（HTTP %d）", res2.StatusCode)}
	}
	return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("连接失败（HTTP %d）", res.StatusCode)}
}

func testGeminiPing(ctx context.Context, client *http.Client, ep AIEndpoint) AIEndpointTestResult {
	res, err := geminiDo(ctx, client, ep.BaseURL, ep.APIKey, "GET", "/models", nil)
	if err != nil {
		return AIEndpointTestResult{OK: false, Message: "连接失败或超时"}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if err != nil {
			return AIEndpointTestResult{OK: false, Message: "读取模型列表失败"}
		}
		var payload struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if json.Unmarshal(b, &payload) != nil {
			return AIEndpointTestResult{OK: false, Message: "模型列表格式不正确"}
		}
		models := uniqueModelIDs(len(payload.Models), func(i int) string { return TrimGeminiModelPrefix(payload.Models[i].Name) })
		return AIEndpointTestResult{
			OK:      true,
			Models:  models,
			Message: fmt.Sprintf("连接成功，已读取 %d 个可用模型", len(models)),
		}
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("认证失败（HTTP %d），请检查 API Key", res.StatusCode)}
	}
	model := TrimGeminiModelPrefix(ep.TextModel)
	if (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed || res.StatusCode == http.StatusNotImplemented) && model != "" {
		body := []byte(JS(Object{"contents": []Object{{"parts": []Object{{"text": "Reply OK"}}}}}))
		res2, err := geminiDo(ctx, client, ep.BaseURL, ep.APIKey, "POST", "/models/"+url.PathEscape(model)+":generateContent", body)
		if err != nil {
			return AIEndpointTestResult{OK: false, Message: "连接失败或超时"}
		}
		defer res2.Body.Close()
		if res2.StatusCode >= 200 && res2.StatusCode < 300 {
			return AIEndpointTestResult{OK: true, Message: fmt.Sprintf("连接成功（模型 %s 可用）", model)}
		}
		if res2.StatusCode == http.StatusUnauthorized || res2.StatusCode == http.StatusForbidden {
			return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("认证失败（HTTP %d），请检查 API Key", res2.StatusCode)}
		}
		return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("连接失败（HTTP %d）", res2.StatusCode)}
	}
	return AIEndpointTestResult{OK: false, Message: fmt.Sprintf("连接失败（HTTP %d）", res.StatusCode)}
}

func uniqueModelIDs(n int, at func(int) string) []string {
	out := make([]string, 0, min(n, 200))
	seen := map[string]struct{}{}
	for i := 0; i < n && len(out) < 200; i++ {
		id := strings.TrimSpace(at(i))
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
