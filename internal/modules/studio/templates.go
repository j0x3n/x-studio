package studio

import (
	"net/http"
	"xstudio/internal/core"
)

func retiredHTML(w http.ResponseWriter, r *http.Request) {
	core.Fail(w, http.StatusGone, "旧 HTML 模板已移除，请使用 AI 出图和出图方案")
}
