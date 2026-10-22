package copywriting

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"xstudio/internal/core"
)

func (a *Module) listBlocks(w http.ResponseWriter, r *http.Request) {
	u := core.CurrentUser(r)
	if u.Role.Scope == "shares" {
		core.PageItems(w, r, []core.CopyBlock{})
		return
	}
	query := "SELECT " + core.CopyBlockColumns + " FROM copy_blocks WHERE archived=?"
	args := []any{r.URL.Query().Get("archived") == "1"}
	if u.Role.Key != "admin" {
		query += " AND (shop_id IS NULL OR shop_id IN (SELECT shop_id FROM user_shops WHERE user_id=?))"
		args = append(args, u.ID)
	}
	if raw := r.URL.Query().Get("shop_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 || (id > 0 && !a.CanShop(u, id)) {
			core.Fail(w, 404, "店铺不存在")
			return
		}
		if id == 0 {
			query += " AND shop_id IS NULL"
		} else {
			query += " AND (shop_id IS NULL OR shop_id=?)"
			args = append(args, id)
		}
	}
	if kind := r.URL.Query().Get("kind"); kind != "" {
		query += " AND kind=?"
		args = append(args, kind)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		query += " AND (instr(name,?)>0 OR instr(title,?)>0 OR instr(body,?)>0)"
		args = append(args, q, q, q)
	}
	rows, err := a.DB.QueryContext(r.Context(), query+" ORDER BY updated_at DESC,id DESC", args...)
	if err != nil {
		core.Fail(w, 500, "读取公共文案失败")
		return
	}
	defer rows.Close()
	items := []core.CopyBlock{}
	for rows.Next() {
		block, err := core.ScanCopyBlock(rows)
		if err != nil {
			core.Fail(w, 500, "读取公共文案失败")
			return
		}
		items = append(items, block)
	}
	if rows.Err() != nil {
		core.Fail(w, 500, "读取公共文案失败")
		return
	}
	core.PageItems(w, r, items)
}

func (a *Module) getBlock(w http.ResponseWriter, r *http.Request) {
	block, err := a.CopyBlock(r.Context(), core.ID(r, "id"))
	if err != nil || !a.CanCopyBlock(core.CurrentUser(r), block, false) {
		core.Fail(w, 404, "公共文案不存在")
		return
	}
	core.WriteJSON(w, 200, core.Object{"block": block})
}

func (a *Module) writeBlock(w http.ResponseWriter, r *http.Request) {
	a.Mu.Lock()
	defer a.Mu.Unlock()
	u := core.CurrentUser(r)
	var fields map[string]json.RawMessage
	if !core.Decode(w, r, &fields) {
		return
	}
	creating := r.Method == "POST"
	block := core.CopyBlock{Categories: []string{}}
	if !creating {
		stored, err := a.CopyBlock(r.Context(), core.ID(r, "id"))
		if err != nil || !a.CanCopyBlock(u, stored, true) {
			core.Fail(w, 404, "公共文案不存在或无权修改")
			return
		}
		block = stored
		var version int
		if json.Unmarshal(fields["version"], &version) != nil || version != block.Version {
			core.Fail(w, 409, "文案已被修改，请刷新后重试")
			return
		}
	}
	base := core.JSONObj(core.JS(block))
	for key, value := range fields {
		if !slices.Contains([]string{"shop_id", "kind", "name", "title", "body", "categories", "archived", "version"}, key) || (key != "shop_id" && string(value) == "null") {
			core.Fail(w, 400, "公共文案字段不正确："+key)
			return
		}
		var decoded any
		if json.Unmarshal(value, &decoded) != nil {
			core.Fail(w, 400, "公共文案字段格式不正确")
			return
		}
		base[key] = decoded
	}
	var next core.CopyBlock
	if json.Unmarshal([]byte(core.JS(base)), &next) != nil {
		core.Fail(w, 400, "公共文案字段类型不正确")
		return
	}
	next.Name, next.Title, next.Body = strings.TrimSpace(next.Name), strings.TrimSpace(next.Title), strings.TrimSpace(next.Body)
	if next.Name == "" || utf8.RuneCountInString(next.Name) > 100 || next.Body == "" || utf8.RuneCountInString(next.Body) > 4000 || utf8.RuneCountInString(next.Title) > 120 || !slices.Contains(core.CopyBlockKinds, next.Kind) || (next.ShopID != nil && *next.ShopID < 1) {
		core.Fail(w, 400, "名称、用途、正文或店铺不正确（正文最多 4000 字）")
		return
	}
	if !a.CanCopyBlock(u, next, true) {
		core.Fail(w, 403, "无权维护此范围的公共文案，全局文案须由全店角色维护")
		return
	}
	if next.ShopID != nil {
		var archived bool
		if a.DB.QueryRowContext(r.Context(), "SELECT archived FROM shops WHERE id=?", *next.ShopID).Scan(&archived) != nil || archived {
			core.Fail(w, 400, "店铺不存在或已归档")
			return
		}
	}
	seen := map[string]bool{}
	for _, key := range next.Categories {
		if _, err := a.CategoryByKey(key); err != nil || seen[key] {
			core.Fail(w, 400, "品类不存在或重复")
			return
		}
		seen[key] = true
	}
	next.Version = block.Version + 1
	next.UpdatedAt = core.Now()
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		core.Fail(w, 500, "保存公共文案失败")
		return
	}
	defer tx.Rollback()
	args := []any{next.ShopID, next.Kind, next.Name, next.Title, next.Body, core.JS(next.Categories), next.Version, next.Archived, next.UpdatedAt}
	status, action := 200, "copy.block.update"
	if creating {
		status, action = 201, "copy.block.create"
		next.CreatedAt = next.UpdatedAt
		args = append(args, u.ID, next.CreatedAt)
		res, e := tx.ExecContext(r.Context(), "INSERT INTO copy_blocks(shop_id,kind,name,title,body,categories,version,archived,updated_at,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)", args...)
		err = e
		if err == nil {
			next.ID, err = res.LastInsertId()
		}
	} else {
		args = append(args, next.ID, block.Version)
		res, e := tx.ExecContext(r.Context(), "UPDATE copy_blocks SET shop_id=?,kind=?,name=?,title=?,body=?,categories=?,version=?,archived=?,updated_at=? WHERE id=? AND version=?", args...)
		err = e
		if err == nil {
			count, _ := res.RowsAffected()
			if count != 1 {
				core.Fail(w, 409, "文案已被修改，请刷新后重试")
				return
			}
		}
	}
	if err == nil {
		err = core.AuditTx(tx, r, action, "copy_block", next.ID, next)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		core.Fail(w, 500, "保存公共文案失败")
		return
	}
	core.WriteJSON(w, status, core.Object{"block": next})
}
