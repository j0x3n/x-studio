package core

import (
	"database/sql"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type AIEndpoint struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"-"`
	HasAPIKey       bool   `json:"has_api_key"`
	APIKeyPreview   string `json:"api_key_preview"`
	TextModel       string `json:"text_model"`
	VisionModel     string `json:"vision_model"`
	ImageModel      string `json:"image_model"`
	ImageAltModel   string `json:"image_alt_model"`
	ImageSize       string `json:"image_size"`
	ReasoningEffort string `json:"reasoning_effort"`
	Enabled         bool   `json:"enabled"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type AIEndpointInput struct {
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
	TextModel       string `json:"text_model"`
	VisionModel     string `json:"vision_model"`
	ImageModel      string `json:"image_model"`
	ImageAltModel   string `json:"image_alt_model"`
	ImageSize       string `json:"image_size"`
	ReasoningEffort string `json:"reasoning_effort"`
	Enabled         *bool  `json:"enabled"`
}

type AIEndpointTestResult struct {
	OK        bool     `json:"ok"`
	Message   string   `json:"message"`
	LatencyMS int64    `json:"latency_ms"`
	Models    []string `json:"models,omitempty"`
	ImageSize string   `json:"image_size,omitempty"`
}

func ProviderRef(id int64) string {
	return fmt.Sprintf("custom:%d", id)
}

func ParseCustomProviderID(ref string) (int64, bool) {
	if !strings.HasPrefix(ref, "custom:") {
		return 0, false
	}
	rest := strings.TrimPrefix(ref, "custom:")
	if rest == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != rest {
		return 0, false
	}
	return id, true
}

func MaskAPIKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "****" + key[len(key)-4:]
}

func ScrubSecret(s, secret string) string {
	if secret == "" || s == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[密钥已隐藏]")
}

func ScrubSecrets(s string, secrets ...string) string {
	if s == "" || len(secrets) == 0 {
		return s
	}
	unique := make([]string, 0, len(secrets))
	seen := make(map[string]struct{}, len(secrets))
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if _, ok := seen[secret]; ok {
			continue
		}
		seen[secret] = struct{}{}
		unique = append(unique, secret)
	}
	sort.Slice(unique, func(i, j int) bool { return len(unique[i]) > len(unique[j]) })
	for _, secret := range unique {
		s = strings.ReplaceAll(s, secret, "[密钥已隐藏]")
	}
	return s
}

func hasControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func hasSpaceOrControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func TrimGeminiModelPrefix(model string) string {
	return strings.TrimPrefix(strings.TrimSpace(model), "models/")
}

func NormalizeOpenAIBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, suffix := range []string{"/chat/completions", "/images/generations", "/images/edits", "/models"} {
		if strings.HasSuffix(u, suffix) {
			u = strings.TrimSuffix(u, suffix)
			break
		}
	}
	return strings.TrimRight(u, "/")
}

func NormalizeGeminiBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	u = strings.TrimSuffix(u, "/models")
	u = strings.TrimRight(u, "/")
	if !strings.HasSuffix(u, "/v1beta") && !strings.HasSuffix(u, "/v1") && !strings.HasSuffix(u, "/v1alpha") {
		u += "/v1beta"
	}
	return u
}

func IsGeminiGoogleHost(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "generativelanguage.googleapis.com" || strings.HasSuffix(host, ".googleapis.com")
}

func ValidateAIEndpointInput(in *AIEndpointInput, requireKey bool) error {
	if in == nil {
		return fmt.Errorf("渠道配置不能为空")
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Protocol = strings.TrimSpace(in.Protocol)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	in.APIKey = strings.TrimSpace(in.APIKey)
	in.TextModel = strings.TrimSpace(in.TextModel)
	in.VisionModel = strings.TrimSpace(in.VisionModel)
	in.ImageModel = strings.TrimSpace(in.ImageModel)
	in.ImageAltModel = strings.TrimSpace(in.ImageAltModel)
	in.ImageSize = strings.TrimSpace(in.ImageSize)
	in.ReasoningEffort = strings.TrimSpace(in.ReasoningEffort)

	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 60 || hasControlChar(in.Name) {
		return fmt.Errorf("渠道名称长度必须是 1–60 字且不含控制字符")
	}
	if in.Protocol != "openai" && in.Protocol != "gemini" {
		return fmt.Errorf("接口协议必须是 openai 或 gemini")
	}
	if in.BaseURL == "" || len(in.BaseURL) > 500 || hasSpaceOrControl(in.BaseURL) {
		return fmt.Errorf("接口地址（Base URL）格式不正确")
	}
	parsed, err := url.Parse(in.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("接口地址必须是有效的 http 或 https 地址")
	}
	if requireKey && in.APIKey == "" {
		return fmt.Errorf("请填写 API Key")
	}
	if in.APIKey != "" && (len(in.APIKey) > 500 || hasSpaceOrControl(in.APIKey)) {
		return fmt.Errorf("API Key 格式不正确")
	}
	if in.Protocol == "gemini" {
		in.TextModel = TrimGeminiModelPrefix(in.TextModel)
		in.VisionModel = TrimGeminiModelPrefix(in.VisionModel)
		in.ImageModel = TrimGeminiModelPrefix(in.ImageModel)
		in.ImageAltModel = TrimGeminiModelPrefix(in.ImageAltModel)
	}
	for _, field := range []struct {
		label, value string
	}{
		{"文本模型", in.TextModel},
		{"看图模型", in.VisionModel},
		{"生图模型", in.ImageModel},
		{"生图备用模型", in.ImageAltModel},
	} {
		if len(field.value) > 120 || hasSpaceOrControl(field.value) {
			return fmt.Errorf("%s名称格式不正确或过长", field.label)
		}
	}
	switch in.ImageSize {
	case "", "1K", "2K", "4K":
	default:
		return fmt.Errorf("Gemini 分辨率必须是空、1K、2K 或 4K")
	}
	switch in.ReasoningEffort {
	case "", "none", "minimal", "low", "medium", "high":
	default:
		return fmt.Errorf("推理强度必须是空、none、minimal、low、medium 或 high")
	}
	return nil
}

func (a *Core) recordSecretKey(key string) {
	if key == "" {
		return
	}
	a.secretMu.Lock()
	if a.secretKeys == nil {
		a.secretKeys = map[string]struct{}{}
	}
	a.secretKeys[key] = struct{}{}
	a.secretMu.Unlock()
}

func (a *Core) RefreshSecretKeys() error {
	rows, err := a.DB.Query("SELECT api_key FROM ai_endpoints WHERE api_key<>''")
	if err != nil {
		return err
	}
	defer rows.Close()
	next := map[string]struct{}{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		if key != "" {
			next[key] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	a.secretMu.Lock()
	if a.secretKeys == nil {
		a.secretKeys = map[string]struct{}{}
	}
	for k := range next {
		a.secretKeys[k] = struct{}{}
	}
	a.secretMu.Unlock()
	return nil
}

func (a *Core) cachedSecrets() []string {
	a.secretMu.RLock()
	defer a.secretMu.RUnlock()
	out := make([]string, 0, len(a.secretKeys)+2)
	if a.Cfg.AIKey != "" {
		out = append(out, a.Cfg.AIKey)
	}
	if a.Cfg.LocalCodexToken != "" {
		out = append(out, a.Cfg.LocalCodexToken)
	}
	for k := range a.secretKeys {
		if k != "" {
			out = append(out, k)
		}
	}
	return out
}

func (a *Core) AllStoredAPIKeys() []string {
	_ = a.RefreshSecretKeys()
	return a.cachedSecrets()
}

func scanAIEndpoint(s Scanner) (AIEndpoint, error) {
	var ep AIEndpoint
	var enabled int
	err := s.Scan(&ep.ID, &ep.Name, &ep.Protocol, &ep.BaseURL, &ep.APIKey, &ep.TextModel, &ep.VisionModel, &ep.ImageModel, &ep.ImageAltModel, &ep.ImageSize, &ep.ReasoningEffort, &enabled, &ep.CreatedAt, &ep.UpdatedAt)
	if err != nil {
		return ep, err
	}
	ep.Enabled = enabled != 0
	ep.HasAPIKey = ep.APIKey != ""
	ep.APIKeyPreview = MaskAPIKey(ep.APIKey)
	return ep, nil
}

const aiEndpointColumns = "id,name,protocol,base_url,api_key,text_model,vision_model,image_model,image_alt_model,image_size,reasoning_effort,enabled,created_at,updated_at"

func (a *Core) ListAIEndpoints() ([]AIEndpoint, error) {
	rows, err := a.DB.Query("SELECT " + aiEndpointColumns + " FROM ai_endpoints ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AIEndpoint{}
	for rows.Next() {
		ep, err := scanAIEndpoint(rows)
		if err != nil {
			return nil, err
		}
		a.recordSecretKey(ep.APIKey)
		out = append(out, ep)
	}
	return out, rows.Err()
}

func (a *Core) GetAIEndpoint(id int64) (AIEndpoint, error) {
	ep, err := scanAIEndpoint(a.DB.QueryRow("SELECT "+aiEndpointColumns+" FROM ai_endpoints WHERE id=?", id))
	if err != nil {
		return ep, err
	}
	a.recordSecretKey(ep.APIKey)
	return ep, nil
}

func (a *Core) EnvAISummary() Object {
	return Object{
		"configured":   a.Cfg.AIKey != "",
		"base_url":     a.Cfg.AIBaseURL,
		"text_model":   a.Cfg.TextModel,
		"vision_model": a.Cfg.VisionModel,
		"image_model":  a.Cfg.ImageModel,
	}
}

func isNoRows(err error) bool {
	return err == sql.ErrNoRows
}
