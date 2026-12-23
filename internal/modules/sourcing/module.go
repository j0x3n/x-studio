// Package sourcing 是选品工作台模块：在选/淘汰款、报价区间与流水、待审池、
// 随手投喂、商家端 Host 隔离报价入口与迁移导入导出。
package sourcing

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"xstudio/internal/core"
)

type Module struct {
	*core.Core
	mu           sync.Mutex
	shareLimitMu sync.Mutex
	shareHits    map[string][]time.Time
}

func New(c *core.Core) *Module {
	return &Module{Core: c, shareHits: map[string][]time.Time{}}
}

func (*Module) Name() string                     { return "sourcing" }
func (*Module) Jobs() map[string]core.JobHandler { return nil }

func (m *Module) Routes(r *core.Router) {
	view := func(pattern string, h http.HandlerFunc) { r.Handle(pattern, core.SourcingView, m.guard(h)) }
	edit := func(pattern string, h http.HandlerFunc) { r.Handle(pattern, core.SourcingEdit, m.guard(h)) }
	admin := func(pattern string, h http.HandlerFunc) { r.Handle(pattern, core.SourcingAdmin, m.guard(h)) }

	view("GET /api/sourcing/summary", m.getSummary)
	view("GET /api/sourcing/items", m.listItems)
	edit("POST /api/sourcing/items", m.createItem)
	view("GET /api/sourcing/items/{id}", m.getItem)
	edit("PATCH /api/sourcing/items/{id}", m.patchItem)
	admin("DELETE /api/sourcing/items/{id}", m.deleteItem)

	edit("POST /api/sourcing/items/{id}/links", m.addLink)
	edit("PATCH /api/sourcing/links/{id}", m.updateLink)
	edit("DELETE /api/sourcing/links/{id}", m.deleteLink)

	view("GET /api/sourcing/items/{id}/notes", m.listNotes)
	edit("POST /api/sourcing/items/{id}/notes", m.addNote)
	edit("DELETE /api/sourcing/notes/{id}", m.deleteNote)

	edit("POST /api/sourcing/items/{id}/media", m.uploadMedia)
	edit("PATCH /api/sourcing/media/{id}", m.patchMedia)
	edit("DELETE /api/sourcing/media/{id}", m.deleteMedia)

	view("GET /api/sourcing/items/{id}/quotes", m.listQuotes)

	view("GET /api/sourcing/candidates", m.listCandidates)
	view("GET /api/sourcing/candidates/{id}", m.getCandidate)
	edit("POST /api/sourcing/candidates/triage", m.batchTriageCandidates)
	edit("POST /api/sourcing/candidates/{id}/triage", m.triageCandidate)
	view("GET /api/sourcing/candidates/{id}/promote-preview", m.promotePreview)
	edit("POST /api/sourcing/candidates/{id}/promote", m.promoteCandidate)

	view("GET /api/sourcing/feed", m.listFeed)
	edit("POST /api/sourcing/feed", m.createFeed)
	edit("DELETE /api/sourcing/feed/{id}", m.deleteFeed)

	view("GET /api/sourcing/agent/known", m.agentKnown)
	view("GET /api/sourcing/agent/feed", m.agentFeed)
	edit("POST /api/sourcing/agent/feed-status", m.agentFeedStatus)
	edit("POST /api/sourcing/agent/candidates", m.agentUpsertCandidates)
	edit("POST /api/sourcing/agent/media", m.agentUploadMedia)
	view("GET /api/sourcing/agent/queue", m.agentQueue)
	view("GET /api/sourcing/agent/media", m.agentDownloadMedia)
	edit("POST /api/sourcing/agent/pailitao", m.agentPailitao)

	view("GET /api/sourcing/settings", m.getSettings)
	admin("PATCH /api/sourcing/settings", m.patchSettings)
	edit("POST /api/sourcing/launch-checkin", m.launchCheckin)

	admin("POST /api/sourcing/import/bundle", m.importBundle)
	admin("POST /api/sourcing/import/selection", m.importSelection)

	view("GET /api/sourcing/export/{fmt}", m.exportData)

	r.Raw("GET /files/sourcing/{path...}", m.guardFiles(m.serveFile))
	// 主域绝不暴露商家端入口或媒体路径，显式返回 404，避免落入 SPA fallback 返回 200 index.html。
	r.Raw("/media/", http.NotFound)
	r.Raw("/share", http.NotFound)
	r.Raw("/share/", http.NotFound)

	if core.NormalizeHost(m.Cfg.QuoteHost) != "" {
		m.RegisterHost(m.Cfg.QuoteHost, m.shareHandler())
	}
}

func (m *Module) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := core.CurrentUser(r)
		if u.ID == 0 {
			core.Fail(w, 401, "请先登录")
			return
		}
		if u.Role.Scope == "shares" {
			core.Fail(w, 403, "没有此操作的权限")
			return
		}
		h(w, r)
	}
}

func (m *Module) guardFiles(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := core.CurrentUser(r)
		if u.ID == 0 {
			core.Fail(w, 401, "请先登录")
			return
		}
		if u.Role.Scope == "shares" || !u.Has(core.SourcingView) {
			core.Fail(w, 403, "没有此操作的权限")
			return
		}
		h(w, r)
	}
}

type dbx interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
}

type scanner interface {
	Scan(dest ...any) error
}

type statusError struct {
	code    int
	message string
}

func (e *statusError) Error() string     { return e.message }
func bad(code int, message string) error { return &statusError{code, message} }

func replyError(w http.ResponseWriter, err error) {
	var he *statusError
	if errors.As(err, &he) {
		core.Fail(w, he.code, he.message)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		core.Fail(w, 404, "记录不存在")
		return
	}
	log.Printf("选品模块操作失败：%v", err)
	core.Fail(w, 500, "选品操作失败")
}
