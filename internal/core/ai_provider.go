package core

import (
	"context"
	"fmt"
	"strings"
)

type ResolvedProvider struct {
	Ref             string // "api", "codex", or "custom:<id>"
	Protocol        string // "openai", "gemini", "codex"
	Name            string
	BaseURL         string
	APIKey          string
	TextModel       string
	VisionModel     string
	ImageModel      string
	ImageAltModel   string
	ImageSize       string
	ReasoningEffort string
}

func (a *Core) ResolveProviderByRef(ref string) (ResolvedProvider, error) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "" || ref == "api":
		return ResolvedProvider{
			Ref:             "api",
			Protocol:        "openai",
			Name:            "环境变量默认 API",
			BaseURL:         a.Cfg.AIBaseURL,
			APIKey:          a.Cfg.AIKey,
			TextModel:       a.Cfg.TextModel,
			VisionModel:     a.Cfg.VisionModel,
			ImageModel:      a.Cfg.ImageModel,
			ReasoningEffort: a.Cfg.ReasoningEffort,
		}, nil
	case ref == "codex":
		return ResolvedProvider{
			Ref:      "codex",
			Protocol: "codex",
			Name:     "本机 Codex",
		}, nil
	default:
		id, ok := ParseCustomProviderID(ref)
		if !ok {
			return ResolvedProvider{}, fmt.Errorf("AI 通道不正确")
		}
		ep, err := a.GetAIEndpoint(id)
		if err != nil || !ep.Enabled {
			return ResolvedProvider{}, fmt.Errorf("所选 AI 渠道不存在或已停用")
		}
		return ResolvedProvider{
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
		}, nil
	}
}

func (a *Core) DefaultTextProviderRef() string {
	s, _ := a.Setting("ai_providers")["text"].(string)
	s = strings.TrimSpace(s)
	if s == "" {
		return "api"
	}
	return s
}

func (a *Core) DefaultImageProviderRef() string {
	s, _ := a.Setting("ai_providers")["image"].(string)
	s = strings.TrimSpace(s)
	if s == "" {
		return "api"
	}
	return s
}

func (a *Core) ResolveTextProvider(ctx context.Context) (ResolvedProvider, error) {
	if ref := ctxTextProvider(ctx); ref != "" {
		return a.ResolveProviderByRef(ref)
	}
	return a.ResolveProviderByRef(a.DefaultTextProviderRef())
}

func (a *Core) ResolveImageProvider(ctx context.Context) (ResolvedProvider, error) {
	if ref := ctxImageProvider(ctx); ref != "" {
		return a.ResolveProviderByRef(ref)
	}
	return a.ResolveProviderByRef(a.DefaultImageProviderRef())
}

func (a *Core) workbenchProvider(kind string) string {
	cfg := a.Setting("ai_providers")
	selected, _ := cfg[kind].(string)
	selected = strings.TrimSpace(selected)
	apply, hasApply := cfg["apply_to_workbench"].(bool)
	if hasApply {
		if !apply {
			return "codex"
		}
		if selected == "" || selected == "api" {
			if a.Cfg.AIKey == "" && a.Cfg.LocalCodexURL != "" && a.Cfg.LocalCodexToken != "" {
				return "codex"
			}
			return "api"
		}
		return selected
	}
	if strings.HasPrefix(selected, "custom:") {
		return selected
	}
	return "codex"
}

func (a *Core) WorkbenchTextProvider() string {
	return a.workbenchProvider("text")
}

func (a *Core) WorkbenchImageProvider() string {
	return a.workbenchProvider("image")
}

func (a *Core) ValidateProviderRef(ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" || ref == "api" || ref == "codex" {
		return nil
	}
	id, ok := ParseCustomProviderID(ref)
	if !ok {
		return fmt.Errorf("AI 通道不正确")
	}
	ep, err := a.GetAIEndpoint(id)
	if err != nil || !ep.Enabled {
		return fmt.Errorf("所选 AI 渠道不存在或已停用")
	}
	return nil
}

func (a *Core) HasImageAI(ctx context.Context) bool {
	p, err := a.ResolveImageProvider(ctx)
	if err != nil {
		return false
	}
	if p.Protocol == "codex" {
		return true
	}
	return p.BaseURL != "" && p.APIKey != ""
}

func (a *Core) HasTextAI(ctx context.Context) bool {
	p, err := a.ResolveTextProvider(ctx)
	if err != nil {
		return false
	}
	if p.Protocol == "codex" {
		return true
	}
	return p.BaseURL != "" && p.APIKey != ""
}
