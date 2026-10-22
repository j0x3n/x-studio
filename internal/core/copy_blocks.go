package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// 公共文案由 copywriting 维护；方案与出图通过这里读取和校验引用。
type CopyBlock struct {
	ID         int64    `json:"id"`
	ShopID     *int64   `json:"shop_id"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Categories []string `json:"categories"`
	Version    int      `json:"version"`
	Archived   bool     `json:"archived"`
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
}

var CopyBlockKinds = []string{"care", "service", "about", "authenticity"}

const CopyBlockColumns = "id,shop_id,kind,name,title,body,categories,version,archived,created_at,updated_at"

func ScanCopyBlock(row Scanner) (block CopyBlock, err error) {
	var raw string
	err = row.Scan(&block.ID, &block.ShopID, &block.Kind, &block.Name, &block.Title, &block.Body, &raw, &block.Version, &block.Archived, &block.CreatedAt, &block.UpdatedAt)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &block.Categories)
	}
	if block.Categories == nil {
		block.Categories = []string{}
	}
	return
}

func (a *Core) CopyBlock(ctx context.Context, id int64) (CopyBlock, error) {
	return ScanCopyBlock(a.DB.QueryRowContext(ctx, "SELECT "+CopyBlockColumns+" FROM copy_blocks WHERE id=?", id))
}

func (a *Core) CanCopyBlock(u User, block CopyBlock, write bool) bool {
	perm := CopyView
	if write {
		perm = CopyEdit
	}
	if u.Disabled || u.Role.Scope == "shares" || !u.Has(perm) {
		return false
	}
	if block.ShopID == nil {
		return !write || u.Role.Scope == "all" || u.Role.Key == "admin"
	}
	return a.CanShop(u, *block.ShopID)
}

func (a *Core) ValidateCopyBlockRefs(ctx context.Context, u User, raw json.RawMessage) error {
	var refs map[string]int64
	if json.Unmarshal(raw, &refs) != nil || refs == nil {
		return fmt.Errorf("copy_blocks 必须是用途到文案段 ID 的对象")
	}
	var entries map[string]json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return fmt.Errorf("公共文案引用格式不正确")
	}
	for kind, id := range refs {
		if !slices.Contains(CopyBlockKinds, kind) || id < 0 || string(entries[kind]) == "null" {
			return fmt.Errorf("公共文案用途或编号不正确")
		}
		if id == 0 {
			continue
		} // 显式沿用商品自己的文案，覆盖方案引用。
		block, err := a.CopyBlock(ctx, id)
		if err != nil || !a.CanCopyBlock(u, block, false) || block.Archived || block.Kind != kind {
			return fmt.Errorf("公共文案不存在、不可见、已归档或用途不匹配")
		}
	}
	return nil
}

func (a *Core) ResolveCopyBlock(ctx context.Context, id, shopID int64, kind, category string) (CopyBlock, error) {
	block, err := a.CopyBlock(ctx, id)
	if err != nil || block.Archived || block.Kind != kind || (block.ShopID != nil && *block.ShopID != shopID) || (len(block.Categories) > 0 && !slices.Contains(block.Categories, category)) {
		return CopyBlock{}, fmt.Errorf("所选公共文案（%s，编号 %d）不可用或不适用此店铺 / 品类，请修改出图方案", kind, id)
	}
	return block, nil
}
