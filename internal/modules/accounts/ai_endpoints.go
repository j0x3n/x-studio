package accounts

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"xstudio/internal/core"
)

func (a *Module) aiEndpoints(w http.ResponseWriter, r *http.Request) {
	items, err := a.ListAIEndpoints()
	if err != nil {
		core.Fail(w, 500, "读取 AI 渠道失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"items": items, "env": a.EnvAISummary()})
}

func decodeBodyWithKeys(w http.ResponseWriter, r *http.Request, v any) (map[string]json.RawMessage, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	rawBytes, err := io.ReadAll(r.Body)
	if err != nil {
		core.Fail(w, 400, "JSON 格式或字段类型不正确，或请求过大")
		return nil, false
	}
	var keys map[string]json.RawMessage
	dec1 := json.NewDecoder(bytes.NewReader(rawBytes))
	if err := dec1.Decode(&keys); err != nil || keys == nil {
		core.Fail(w, 400, "JSON 格式或字段类型不正确，或请求过大")
		return nil, false
	}
	if err := dec1.Decode(new(any)); err != io.EOF {
		core.Fail(w, 400, "只能提交一个 JSON 值")
		return nil, false
	}
	dec2 := json.NewDecoder(bytes.NewReader(rawBytes))
	if err := dec2.Decode(v); err != nil {
		core.Fail(w, 400, "JSON 格式或字段类型不正确，或请求过大")
		return nil, false
	}
	return keys, true
}

func endpointAuditDetail(ep core.AIEndpoint) core.Object {
	return core.Object{
		"name":        ep.Name,
		"protocol":    ep.Protocol,
		"base_url":    ep.BaseURL,
		"text_model":  ep.TextModel,
		"image_model": ep.ImageModel,
		"enabled":     ep.Enabled,
	}
}

func (a *Module) aiEndpointInUseTx(tx *sql.Tx, ref string) (bool, error) {
	var raw string
	err := tx.QueryRow("SELECT value FROM settings WHERE key='ai_providers'").Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	cfg := core.JSONObj(raw)
	return cfg["text"] == ref || cfg["image"] == ref, nil
}

func (a *Module) createAIEndpoint(w http.ResponseWriter, r *http.Request) {
	var in core.AIEndpointInput
	if !core.Decode(w, r, &in) {
		return
	}
	if err := core.ValidateAIEndpointInput(&in, true); err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	enabled := 1
	if in.Enabled != nil && !*in.Enabled {
		enabled = 0
	}
	now := core.Now()
	a.Mu.Lock()
	defer a.Mu.Unlock()
	tx, err := a.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "保存 AI 渠道失败")
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO ai_endpoints(name,protocol,base_url,api_key,text_model,vision_model,image_model,image_alt_model,image_size,reasoning_effort,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		in.Name, in.Protocol, in.BaseURL, in.APIKey, in.TextModel, in.VisionModel, in.ImageModel, in.ImageAltModel, in.ImageSize, in.ReasoningEffort, enabled, now, now)
	if err != nil {
		core.Fail(w, 500, "保存 AI 渠道失败")
		return
	}
	id, _ := res.LastInsertId()
	auditObj := core.Object{
		"name":        in.Name,
		"protocol":    in.Protocol,
		"base_url":    in.BaseURL,
		"text_model":  in.TextModel,
		"image_model": in.ImageModel,
		"enabled":     enabled != 0,
	}
	if core.AuditTx(tx, r, "ai_endpoint.create", "ai_endpoint", id, auditObj) != nil || tx.Commit() != nil {
		core.Fail(w, 500, "保存 AI 渠道失败")
		return
	}
	item, err := a.GetAIEndpoint(id)
	if err != nil {
		core.Fail(w, 500, "读取 AI 渠道失败")
		return
	}
	core.WriteJSON(w, 201, core.Object{"item": item})
}

func (a *Module) patchAIEndpoint(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id < 1 {
		core.Fail(w, 404, "AI 渠道不存在")
		return
	}
	var in core.AIEndpointInput
	keys, ok := decodeBodyWithKeys(w, r, &in)
	if !ok {
		return
	}
	a.Mu.Lock()
	defer a.Mu.Unlock()
	existing, err := a.GetAIEndpoint(id)
	if err != nil {
		core.Fail(w, 404, "AI 渠道不存在")
		return
	}
	merged := core.AIEndpointInput{
		Name:            existing.Name,
		Protocol:        existing.Protocol,
		BaseURL:         existing.BaseURL,
		APIKey:          existing.APIKey,
		TextModel:       existing.TextModel,
		VisionModel:     existing.VisionModel,
		ImageModel:      existing.ImageModel,
		ImageAltModel:   existing.ImageAltModel,
		ImageSize:       existing.ImageSize,
		ReasoningEffort: existing.ReasoningEffort,
	}
	if _, has := keys["name"]; has {
		merged.Name = in.Name
	}
	if _, has := keys["protocol"]; has {
		merged.Protocol = in.Protocol
	}
	if _, has := keys["base_url"]; has {
		merged.BaseURL = in.BaseURL
	}
	if _, has := keys["api_key"]; has && strings.TrimSpace(in.APIKey) != "" {
		merged.APIKey = in.APIKey
	}
	if _, has := keys["text_model"]; has {
		merged.TextModel = in.TextModel
	}
	if _, has := keys["vision_model"]; has {
		merged.VisionModel = in.VisionModel
	}
	if _, has := keys["image_model"]; has {
		merged.ImageModel = in.ImageModel
	}
	if _, has := keys["image_alt_model"]; has {
		merged.ImageAltModel = in.ImageAltModel
	}
	if _, has := keys["image_size"]; has {
		merged.ImageSize = in.ImageSize
	}
	if _, has := keys["reasoning_effort"]; has {
		merged.ReasoningEffort = in.ReasoningEffort
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if err := core.ValidateAIEndpointInput(&merged, false); err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	tx, err := a.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "更新 AI 渠道失败")
		return
	}
	defer tx.Rollback()
	if !enabled {
		inUse, err := a.aiEndpointInUseTx(tx, core.ProviderRef(id))
		if err != nil {
			core.Fail(w, 500, "检查渠道引用失败")
			return
		}
		if inUse {
			core.Fail(w, 409, "该渠道正在被当前通道使用，请先切换后再停用")
			return
		}
	}
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}
	if _, err := tx.Exec(`UPDATE ai_endpoints SET name=?,protocol=?,base_url=?,api_key=?,text_model=?,vision_model=?,image_model=?,image_alt_model=?,image_size=?,reasoning_effort=?,enabled=?,updated_at=? WHERE id=?`,
		merged.Name, merged.Protocol, merged.BaseURL, merged.APIKey, merged.TextModel, merged.VisionModel, merged.ImageModel, merged.ImageAltModel, merged.ImageSize, merged.ReasoningEffort, enabledInt, core.Now(), id); err != nil {
		core.Fail(w, 500, "更新 AI 渠道失败")
		return
	}
	auditObj := core.Object{
		"name":        merged.Name,
		"protocol":    merged.Protocol,
		"base_url":    merged.BaseURL,
		"text_model":  merged.TextModel,
		"image_model": merged.ImageModel,
		"enabled":     enabled,
	}
	if core.AuditTx(tx, r, "ai_endpoint.update", "ai_endpoint", id, auditObj) != nil || tx.Commit() != nil {
		core.Fail(w, 500, "更新 AI 渠道失败")
		return
	}
	item, err := a.GetAIEndpoint(id)
	if err != nil {
		core.Fail(w, 500, "读取 AI 渠道失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"item": item})
}

func (a *Module) deleteAIEndpoint(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id < 1 {
		core.Fail(w, 404, "AI 渠道不存在")
		return
	}
	a.Mu.Lock()
	defer a.Mu.Unlock()
	existing, err := a.GetAIEndpoint(id)
	if err != nil {
		core.Fail(w, 404, "AI 渠道不存在")
		return
	}
	tx, err := a.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "删除 AI 渠道失败")
		return
	}
	defer tx.Rollback()
	inUse, err := a.aiEndpointInUseTx(tx, core.ProviderRef(id))
	if err != nil {
		core.Fail(w, 500, "检查渠道引用失败")
		return
	}
	if inUse {
		core.Fail(w, 409, "该渠道正在被当前通道使用，请先切换后再删除")
		return
	}
	if _, err := tx.Exec("DELETE FROM ai_endpoints WHERE id=?", id); err != nil {
		core.Fail(w, 500, "删除 AI 渠道失败")
		return
	}
	if core.AuditTx(tx, r, "ai_endpoint.delete", "ai_endpoint", id, endpointAuditDetail(existing)) != nil || tx.Commit() != nil {
		core.Fail(w, 500, "删除 AI 渠道失败")
		return
	}
	_ = a.RefreshSecretKeys()
	core.WriteJSON(w, 200, core.Object{"deleted": true})
}

func (a *Module) testAIEndpoint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   int64  `json:"id"`
		Mode string `json:"mode"`
		core.AIEndpointInput
	}
	keys, ok := decodeBodyWithKeys(w, r, &in)
	if !ok {
		return
	}
	merged := in.AIEndpointInput
	if in.ID > 0 {
		existing, err := a.GetAIEndpoint(in.ID)
		if err != nil {
			core.Fail(w, 404, "AI 渠道不存在")
			return
		}
		draft := merged
		merged = core.AIEndpointInput{
			Name:            existing.Name,
			Protocol:        existing.Protocol,
			BaseURL:         existing.BaseURL,
			APIKey:          existing.APIKey,
			TextModel:       existing.TextModel,
			VisionModel:     existing.VisionModel,
			ImageModel:      existing.ImageModel,
			ImageAltModel:   existing.ImageAltModel,
			ImageSize:       existing.ImageSize,
			ReasoningEffort: existing.ReasoningEffort,
		}
		if _, has := keys["name"]; has && strings.TrimSpace(draft.Name) != "" {
			merged.Name = draft.Name
		}
		if _, has := keys["protocol"]; has && strings.TrimSpace(draft.Protocol) != "" {
			merged.Protocol = draft.Protocol
		}
		if _, has := keys["base_url"]; has && strings.TrimSpace(draft.BaseURL) != "" {
			merged.BaseURL = draft.BaseURL
		}
		if _, has := keys["api_key"]; has && strings.TrimSpace(draft.APIKey) != "" {
			merged.APIKey = draft.APIKey
		}
		if _, has := keys["text_model"]; has {
			merged.TextModel = draft.TextModel
		}
		if _, has := keys["vision_model"]; has {
			merged.VisionModel = draft.VisionModel
		}
		if _, has := keys["image_model"]; has {
			merged.ImageModel = draft.ImageModel
		}
		if _, has := keys["image_alt_model"]; has {
			merged.ImageAltModel = draft.ImageAltModel
		}
		if _, has := keys["image_size"]; has {
			merged.ImageSize = draft.ImageSize
		}
		if _, has := keys["reasoning_effort"]; has {
			merged.ReasoningEffort = draft.ReasoningEffort
		}
	}
	if strings.TrimSpace(merged.Name) == "" {
		merged.Name = "测试渠道"
	}
	if err := core.ValidateAIEndpointInput(&merged, true); err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	ep := core.AIEndpoint{
		ID:              in.ID,
		Name:            merged.Name,
		Protocol:        merged.Protocol,
		BaseURL:         merged.BaseURL,
		APIKey:          merged.APIKey,
		TextModel:       merged.TextModel,
		VisionModel:     merged.VisionModel,
		ImageModel:      merged.ImageModel,
		ImageAltModel:   merged.ImageAltModel,
		ImageSize:       merged.ImageSize,
		ReasoningEffort: merged.ReasoningEffort,
		Enabled:         true,
	}
	res := a.TestAIEndpoint(r.Context(), ep, in.Mode)
	core.WriteJSON(w, 200, res)
}
