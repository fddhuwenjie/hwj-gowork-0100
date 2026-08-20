package httpapi

import (
	"net/http"
)

// SectionOverview 断面总览派生查询。
func (h *Handler) SectionOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := h.svcs.Overview.SectionOverview(r.Context(), pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, overview)
}
