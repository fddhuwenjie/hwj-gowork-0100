package httpapi

import (
	"log/slog"
	"net/http"

	"bridgemon/internal/domain"
	"bridgemon/internal/jobs"
	"bridgemon/internal/service"
	"bridgemon/internal/store"
)

// Handler 聚合 HTTP 处理器依赖。
type Handler struct {
	svcs   *service.Services
	repos  *store.Repos
	db     *store.DB
	worker *jobs.Worker
	logger *slog.Logger
}

// NewHandler 构造处理器。
func NewHandler(svcs *service.Services, repos *store.Repos, db *store.DB, worker *jobs.Worker, logger *slog.Logger) *Handler {
	return &Handler{svcs: svcs, repos: repos, db: db, worker: worker, logger: logger}
}

// Healthz 返回存活状态。
func (h *Handler) Healthz(w http.ResponseWriter, r *http.Request) {
	if err := h.db.Ping(r.Context()); err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ---- 断面 ----

// CreateSection 布设断面。
func (h *Handler) CreateSection(w http.ResponseWriter, r *http.Request) {
	var in service.CreateSectionInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	sec, replay, err := h.svcs.Daily.CreateSection(r.Context(), in, idempotencyKey(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	RespondJSON(w, status, sec)
}

// ListSections 分页查询断面。
func (h *Handler) ListSections(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.SectionSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Sections.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// GetSection 查询单个断面。
func (h *Handler) GetSection(w http.ResponseWriter, r *http.Request) {
	sec, err := h.repos.Sections.GetByID(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, sec)
}

// TransitionSection 断面状态流转。
func (h *Handler) TransitionSection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Next    string `json:"next"`
		Version int64  `json:"version"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	sec, err := h.svcs.Daily.TransitionSection(r.Context(), pathID(r, "id"), in.Next, in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, sec)
}

// SegmentSummary 区段断面统计（派生查询）。
func (h *Handler) SegmentSummary(w http.ResponseWriter, r *http.Request) {
	out, err := h.svcs.Query.SegmentSummary(r.Context())
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"items": out})
}

// ---- 采集仪 ----

// CreateCollector 注册采集仪。
func (h *Handler) CreateCollector(w http.ResponseWriter, r *http.Request) {
	var in service.CreateCollectorInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	c, replay, err := h.svcs.Daily.CreateCollector(r.Context(), in, idempotencyKey(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	RespondJSON(w, status, c)
}

// ListCollectors 分页查询采集仪。
func (h *Handler) ListCollectors(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.CollectorSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Collectors.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// GetCollector 查询单个采集仪。
func (h *Handler) GetCollector(w http.ResponseWriter, r *http.Request) {
	c, err := h.repos.Collectors.GetByID(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, c)
}

// ReportDrift 上报采集仪时钟漂移。
func (h *Handler) ReportDrift(w http.ResponseWriter, r *http.Request) {
	var in service.ReportDriftInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	in.Actor = actorOf(r)
	c, err := h.svcs.Daily.ReportDrift(r.Context(), pathID(r, "id"), in)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, c)
}

// SetCollectorStatus 变更采集仪状态。
func (h *Handler) SetCollectorStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status  string `json:"status"`
		Version int64  `json:"version"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	c, err := h.svcs.Daily.SetCollectorStatus(r.Context(), pathID(r, "id"), in.Status, in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, c)
}

// CollectorDriftSegments 查询单台采集仪漂移超限数据段数量。
func (h *Handler) CollectorDriftSegments(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	c, err := h.repos.Collectors.GetByID(r.Context(), h.db, id)
	if err != nil {
		RespondError(w, err)
		return
	}
	n, err := h.repos.Windows.CountDriftExceeded(r.Context(), h.db, id, c.DriftThresholdMs)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{
		"collector_id": id, "code": c.Code, "threshold_ms": c.DriftThresholdMs, "exceed_count": n,
	})
}
