package core

import "net/http"

type Permission struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

const (
	ModelView        = "model.view"
	ModelManage      = "model.manage"
	ProductView      = "product.view"
	ProductCost      = "product.cost"
	ProductEdit      = "product.edit"
	ProductDeleteOwn = "product.delete_own"
	ProductDeleteAny = "product.delete_any"
	AssetUpload      = "asset.upload"
	AssetUpscale     = "asset.upscale"
	AssetProcess     = "asset.process"
	AssetDeleteOwn   = "asset.delete_own"
	AssetDeleteAny   = "asset.delete_any"
	CopyView         = "copy.view"
	CopyEdit         = "copy.edit"
	TemplateManage   = "template.manage"
	RenderRun        = "render.run"
	ExportRun        = "export.run"
	RenderReview     = "render.review"
	AdminUsers       = "admin.users"
	AdminShops       = "admin.shops"
	AdminSettings    = "admin.settings"
	AdminAudit       = "admin.audit"
	ShareManage      = "share.manage"
	TaskView         = "task.view"
	TaskManage       = "task.manage"
	KBView           = "kb.view"
	KBEdit           = "kb.edit"
	InventoryView    = "inventory.view"
	InventoryEdit    = "inventory.edit"
	PurchaseManage   = "purchase.manage"
	OrderView        = "order.view"
	OrderManage      = "order.manage"
	FinanceView      = "finance.view"
	FinanceEdit      = "finance.edit"
	CreativeRun      = "creative.run"
	CreativeReview   = "creative.review"
	CreativeTemplate = "creative.template"
	MarketView       = "market.view"
	MarketImport     = "market.import"
	OpsAdvice        = "ops.advice"
	SourcingView     = "sourcing.view"
	SourcingEdit     = "sourcing.edit"
	SourcingAdmin    = "sourcing.admin"
)

// MarketIngest / SourcingAgent 只用于个人令牌的范围，不是角色权限点，不出现在 Permissions 里。
const (
	MarketIngest  = "market.ingest"
	SourcingAgent = "sourcing.agent"
)

var Permissions = []Permission{
	{ProductView, "查看", "商品"}, {ProductCost, "查看成本与货源", "商品"}, {ProductEdit, "新建与编辑", "商品"}, {ProductDeleteOwn, "删除本人创建", "商品"}, {ProductDeleteAny, "删除全部", "商品"},
	{AssetUpload, "上传", "素材"}, {AssetUpscale, "AI 高清化", "素材"}, {AssetProcess, "图片处理", "素材"}, {AssetDeleteOwn, "删除本人上传", "素材"}, {AssetDeleteAny, "删除全部", "素材"},
	{ModelView, "查看", "模特"}, {ModelManage, "管理", "模特"},
	{CopyView, "查看", "文案"}, {CopyEdit, "编辑", "文案"},
	{TemplateManage, "管理", "模板"},
	{CreativeRun, "生成与导出", "AI 出图"}, {CreativeReview, "质量复核", "AI 出图"}, {CreativeTemplate, "模板与店铺配置", "AI 出图"},
	{RenderRun, "发起任务", "出图（旧版）"}, {ExportRun, "导出下载", "出图（旧版）"}, {RenderReview, "审核", "出图（旧版）"},
	{SourcingView, "查看", "选品"}, {SourcingEdit, "审核与编辑", "选品"}, {SourcingAdmin, "规则与导入管理", "选品"},
	{MarketView, "查看数据", "数据与运营"}, {MarketImport, "导入与采集", "数据与运营"}, {OpsAdvice, "运营建议", "数据与运营"},
	{TaskView, "查看与处理", "任务"}, {TaskManage, "分配与全局管理", "任务"},
	{InventoryView, "查看", "库存"}, {InventoryEdit, "编辑与出入库", "库存"},
	{PurchaseManage, "管理（供应商 / 采购 / 质检）", "采购"},
	{OrderView, "查看", "订单"}, {OrderManage, "管理（录单 / 发货 / 售后）", "订单"},
	{FinanceView, "查看", "财务"}, {FinanceEdit, "修改", "财务"},
	{KBView, "查看", "知识库"}, {KBEdit, "编辑", "知识库"},
	{AdminUsers, "成员、角色与额度管理", "系统管理"}, {AdminShops, "店铺管理", "系统管理"}, {AdminSettings, "系统设置", "系统管理"}, {AdminAudit, "审计日志", "系统管理"}, {ShareManage, "外部协作分享", "系统管理"},
}

func KnownPermission(p string) bool {
	for _, v := range Permissions {
		if v.Key == p {
			return true
		}
	}
	return false
}
func (u User) Has(p string) bool {
	if u.Role.Key == "admin" {
		return true
	}
	for _, v := range u.Role.Perms {
		if v == p {
			return true
		}
	}
	return false
}
func (a *Core) CanShop(u User, id int64) bool {
	if u.Role.Key == "admin" {
		return true
	}
	if u.Role.Scope != "shops" {
		return false
	}
	var n int
	_ = a.DB.QueryRow("SELECT count(*) FROM user_shops WHERE user_id=? AND shop_id=?", u.ID, id).Scan(&n)
	return n > 0
}
func (a *Core) CanProduct(u User, id int64) bool {
	var n int
	if u.Role.Key == "admin" {
		_ = a.DB.QueryRow("SELECT count(*) FROM products WHERE id=?", id).Scan(&n)
	} else if u.Role.Scope == "shares" {
		_ = a.DB.QueryRow("SELECT count(*) FROM shares WHERE user_id=? AND product_id=?", u.ID, id).Scan(&n)
	} else {
		_ = a.DB.QueryRow("SELECT count(*) FROM products p WHERE p.id=? AND (p.created_by=? OR EXISTS(SELECT 1 FROM listings l JOIN user_shops us ON us.shop_id=l.shop_id WHERE l.product_id=p.id AND us.user_id=?))", id, u.ID, u.ID).Scan(&n)
	}
	return n > 0
}
func (a *Core) CanListing(u User, id int64) bool {
	var shop int64
	if a.DB.QueryRow("SELECT shop_id FROM listings WHERE id=?", id).Scan(&shop) != nil {
		return false
	}
	return a.CanShop(u, shop)
}
func (a *Core) RequireProduct(w http.ResponseWriter, r *http.Request, id int64, write bool) bool {
	if !a.CanProduct(CurrentUser(r), id) {
		Fail(w, 404, "商品不存在")
		return false
	}
	if write && a.ActiveProduct(id) {
		Fail(w, 409, "此商品正在排队或处理中，请等待任务完成")
		return false
	}
	return true
}
func (a *Core) RequireListing(w http.ResponseWriter, r *http.Request, id int64, write bool) bool {
	if !a.CanListing(CurrentUser(r), id) {
		Fail(w, 404, "上架版本不存在")
		return false
	}
	if write && a.Active("listing", id) {
		Fail(w, 409, "此上架版本正在排队或处理中")
		return false
	}
	return true
}
func (a *Core) CanUpload(u User, id int64) bool {
	if !u.Has(AssetUpload) || !a.CanProduct(u, id) {
		return false
	}
	if u.Role.Scope != "shares" {
		return true
	}
	var yes bool
	_ = a.DB.QueryRow("SELECT can_upload FROM shares WHERE product_id=? AND user_id=?", id, u.ID).Scan(&yes)
	return yes
}
