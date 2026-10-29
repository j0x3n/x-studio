package pipeline

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"xstudio/internal/core"
)

func serveRoot(w http.ResponseWriter, r *http.Request, root, name string) {
	core.ServeRoot(w, r, root, name)
}

// HTML 详情成品使用内容哈希文件名；画布、参考图和整套压缩包不从此入口开放。
var detailImagePath = regexp.MustCompile(`^AI出图/detail-[0-9]+-[0-9a-f]{64}\.png$`)

func (a *Module) files(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if !a.RequireProduct(w, r, id, false) {
		return
	}
	name := r.PathValue("path")
	if !hasPrefix(name, "原图/", "照片/") {
		fail(w, 404, "文件不存在")
		return
	}
	if a.serveThumbnail(w, r, id, name) {
		return
	}
	serveRoot(w, r, a.Dir(id), name)
}
func (a *Module) listingFiles(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if !a.RequireListing(w, r, id, false) {
		return
	}
	if !hasPrefix(r.PathValue("path"), "导出/") && !detailImagePath.MatchString(r.PathValue("path")) {
		fail(w, 404, "文件不存在")
		return
	}
	if a.serveThumbnailRoot(w, r, a.ListingDir(id), r.PathValue("path")) {
		return
	}
	serveRoot(w, r, a.ListingDir(id), r.PathValue("path"))
}
func (a *Module) download(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if !a.RequireListing(w, r, id, false) {
		return
	}
	if code, msg := a.aiDownloadBlock(id); code != 0 {
		fail(w, code, msg)
		return
	}
	_, statErr := os.Stat(filepath.Join(a.ListingDir(id), "导出.zip"))
	if code, msg := a.checkDownloadReview(id, statErr == nil); code != 0 {
		fail(w, code, msg)
		return
	}
	if statErr != nil {
		fail(w, 404, "导出文件不存在")
		return
	}
	a.Audit(r, "export.run", "listing", id, Object{"stage": "download"})
	w.Header().Set("Content-Disposition", `attachment; filename="export.zip"; filename*=UTF-8''%E5%AF%BC%E5%87%BA.zip`)
	serveRoot(w, r, a.ListingDir(id), "导出.zip")
}
func (a *Module) checkDownloadReview(listingID int64, hasZip bool) (int, string) {
	var raw string
	if err := a.DB.QueryRow("SELECT value FROM studio_settings WHERE key='require_review'").Scan(&raw); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return 500, "读取出图设置失败"
		}
		raw = "true"
	}
	if raw == "false" || raw == "0" {
		return 0, ""
	}
	var status string
	var renderedJobID int64
	if err := a.DB.QueryRow("SELECT review_status, coalesce(rendered_job_id, 0) FROM listing_render WHERE listing_id=?", listingID).Scan(&status, &renderedJobID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if !hasZip {
				return 0, ""
			}
			return 409, "出图结果还没审核通过"
		}
		return 500, "读取审核状态失败"
	}
	if !hasZip && renderedJobID == 0 && (status == "" || status == "none") {
		return 0, ""
	}
	if status != "approved" {
		return 409, "出图结果还没审核通过"
	}
	return 0, ""
}
func (a *Module) aiDownloadBlock(listingID int64) (int, string) {
	var mode, rendered string
	err := a.DB.QueryRow("SELECT mode, rendered_template FROM listing_render WHERE listing_id=?", listingID).Scan(&mode, &rendered)
	if err != nil {
		return 0, ""
	}
	if mode == "ai" && rendered == "ai" {
		return 409, "AI 出图请到商品详情的「AI 出图」标签导出"
	}
	return 0, ""
}

func RemovePhotoOutputs(c *core.Core, id int64, code string) {
	if code == "" || !codePattern.MatchString(code) {
		return
	}
	for _, ext := range []string{".jpg", "_白底.jpg", "_透明.png"} {
		_ = os.Remove(filepath.Join(c.Dir(id), "照片", code+ext))
	}
}
