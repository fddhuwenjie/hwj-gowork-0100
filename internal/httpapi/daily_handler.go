package httpapi

import (
	"net/http"

	"bridgemon/internal/domain"
	"bridgemon/internal/service"
)

// ---- 应变计 ----

// InstallGauge 安装应变计。
func (h *Handler) InstallGauge(w http.ResponseWriter, r *http.Request) {
	var in service.InstallGaugeInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	g, replay, err := h.svcs.Daily.InstallGauge(r.Context(), in, idempotencyKey(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	RespondJSON(w, status, g)
}

// ListGauges 分页查询应变计。
func (h *Handler) ListGauges(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.GaugeSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Gauges.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// GetGauge 查询单个应变计。
func (h *Handler) GetGauge(w http.ResponseWriter, r *http.Request) {
	g, err := h.repos.Gauges.GetByID(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, g)
}

// TransitionGauge 应变计状态流转。
func (h *Handler) TransitionGauge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Next    string `json:"next"`
		Version int64  `json:"version"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	g, err := h.svcs.Daily.TransitionGauge(r.Context(), pathID(r, "id"), in.Next, in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, g)
}

// AddBaseline 登记基线版本。
func (h *Handler) AddBaseline(w http.ResponseWriter, r *http.Request) {
	var in service.AddBaselineInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	b, err := h.svcs.Daily.AddBaseline(r.Context(), pathID(r, "id"), in)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusCreated, b)
}

// ListBaselines 分页查询基线。
func (h *Handler) ListBaselines(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.BaselineSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Baselines.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// ListGaugeBaselines 查询应变计全部基线版本。
func (h *Handler) ListGaugeBaselines(w http.ResponseWriter, r *http.Request) {
	items, err := h.repos.Baselines.ListByGauge(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---- 采样窗口与环境 ----

// CreateWindow 创建采样窗口。
func (h *Handler) CreateWindow(w http.ResponseWriter, r *http.Request) {
	var in service.CreateWindowInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	win, replay, err := h.svcs.Daily.CreateWindow(r.Context(), in, idempotencyKey(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	RespondJSON(w, status, win)
}

// ListWindows 分页查询窗口。
func (h *Handler) ListWindows(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.WindowSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Windows.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// GetWindow 查询单个窗口。
func (h *Handler) GetWindow(w http.ResponseWriter, r *http.Request) {
	win, err := h.repos.Windows.GetByID(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, win)
}

// IngestWindow 数据回传。
func (h *Handler) IngestWindow(w http.ResponseWriter, r *http.Request) {
	var in service.IngestInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	win, replay, err := h.svcs.Daily.IngestWindow(r.Context(), pathID(r, "id"), in, idempotencyKey(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	status := http.StatusOK
	if replay {
		w.Header().Set("X-Idempotent-Replay", "true")
	}
	RespondJSON(w, status, win)
}

// AttachEnv 关联环境参数。
func (h *Handler) AttachEnv(w http.ResponseWriter, r *http.Request) {
	var in service.AttachEnvInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	rec, err := h.svcs.Daily.AttachEnv(r.Context(), pathID(r, "id"), in)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusCreated, rec)
}

// ListEnvRecords 分页查询环境记录。
func (h *Handler) ListEnvRecords(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.EnvSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Env.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}
