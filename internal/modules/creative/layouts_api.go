package creative

import (
	"net/http"
	"xstudio/internal/core"
)

func (a *Module) detailLayoutsList(w http.ResponseWriter, r *http.Request) {
	items, defaultKey := a.DetailLayouts()
	core.WriteJSON(w, 200, core.Object{"items": items, "default": defaultKey})
}
