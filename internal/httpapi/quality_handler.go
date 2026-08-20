package httpapi

import (
	"net/http"
	"strconv"

	"bridgemon/internal/domain"
	"bridgemon/internal/service"
)

// ---- 质量核查与复核归档 ----

// RunQualityCheck 执行质量核查。
func (h *Handler) RunQualityCheck(w http.ResponseWriter, r *http.Request) {
	var in service.RunCheckInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	in.Actor = actorOf(r)
	c, replay, err := h.svcs.Quality.RunCheck(r.Context(), in, idempotencyKey(r))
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

// ListQualityChecks 分页查询核查记录。
func (h *Handler) ListQualityChecks(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.QualitySortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Quality.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// GetQualityCheck 查询单个核查记录。
func (h *Handler) GetQualityCheck(w http.ResponseWriter, r *http.Request) {
	c, err := h.repos.Quality.GetByID(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, c)
}

// SubmitReview 提交人工复核结论。
func (h *Handler) SubmitReview(w http.ResponseWriter, r *http.Request) {
	var in service.SubmitReviewInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	c, err := h.svcs.Quality.SubmitReview(r.Context(), pathID(r, "id"), in)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, c)
}

// ArchiveQualityCheck 归档核查记录。
func (h *Handler) ArchiveQualityCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int64 `json:"version"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	c, err := h.svcs.Quality.Archive(r.Context(), pathID(r, "id"), in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, c)
}

// QualityBatches 执行批次汇总（派生查询）。
func (h *Handler) QualityBatches(w http.ResponseWriter, r *http.Request) {
	out, err := h.svcs.Query.BatchSummaries(r.Context())
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"items": out})
}

// RuleVersions 返回规则版本列表。
func (h *Handler) RuleVersions(w http.ResponseWriter, r *http.Request) {
	RespondJSON(w, http.StatusOK, map[string]any{"items": h.svcs.Query.RuleVersions()})
}

// ---- 派生查询 ----

// RiskGauges 近 N 天缺失率超阈值且未复测的应变计及关联断面。
func (h *Handler) RiskGauges(w http.ResponseWriter, r *http.Request) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			RespondError(w, domain.Validation("days 必须为整数"))
			return
		}
		days = n
	}
	ruleVersion := r.URL.Query().Get("rule_version")
	out, err := h.svcs.Query.RiskGauges(r.Context(), days, ruleVersion)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"items": out, "days": days})
}

// DriftSegments 各采集仪漂移超限数据段数量。
func (h *Handler) DriftSegments(w http.ResponseWriter, r *http.Request) {
	out, err := h.svcs.Query.DriftSegments(r.Context())
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"items": out})
}

// ---- 后台任务与审计 ----

// EnqueueJob 手工提交后台任务。
func (h *Handler) EnqueueJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type        string         `json:"type"`
		Payload     map[string]any `json:"payload"`
		MaxAttempts int            `json:"max_attempts"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	j, err := h.worker.Enqueue(r.Context(), in.Type, in.Payload, in.MaxAttempts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusCreated, j)
}

// ListJobs 分页查询后台任务。
func (h *Handler) ListJobs(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.JobSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Jobs.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// ListAuditRecords 分页查询审计记录。
func (h *Handler) ListAuditRecords(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.AuditSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Audit.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}
