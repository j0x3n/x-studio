package accounts

import (
	"net/http"
	"xstudio/internal/core"
)

func (a *Module) localCodexStatus(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, a.LocalCodexStatus(r.Context()))
}
