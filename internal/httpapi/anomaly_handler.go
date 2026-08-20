package httpapi

import (
	"net/http"

	"bridgemon/internal/domain"
	"bridgemon/internal/service"
)

// ---- 异常事件 ----

// CreateAnomaly 人工登记异常。
func (h *Handler) CreateAnomaly(w http.ResponseWriter, r *http.Request) {
	var in service.CreateAnomalyInput
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	a, replay, err := h.svcs.Anomaly.CreateAnomaly(r.Context(), in, idempotencyKey(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	RespondJSON(w, status, a)
}

// ListAnomalies 分页查询异常。
func (h *Handler) ListAnomalies(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.AnomalySortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Anomalies.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// GetAnomaly 查询单个异常。
func (h *Handler) GetAnomaly(w http.ResponseWriter, r *http.Request) {
	a, err := h.repos.Anomalies.GetByID(r.Context(), h.db, pathID(r, "id"))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, a)
}

// TransitionAnomaly 异常状态流转。
func (h *Handler) TransitionAnomaly(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Next    string `json:"next"`
		Version int64  `json:"version"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	a, err := h.svcs.Anomaly.TransitionAnomaly(r.Context(), pathID(r, "id"), in.Next, in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, a)
}

// BatchAcknowledge 批量确认异常（部分失败）。
func (h *Handler) BatchAcknowledge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 200 {
		RespondError(w, domain.Validation("ids 数量须在 1-200 之间"))
		return
	}
	results := h.svcs.Anomaly.BatchAcknowledge(r.Context(), in.IDs, actorOf(r))
	okCount := 0
	for _, res := range results {
		if res.OK {
			okCount++
		}
	}
	RespondJSON(w, http.StatusOK, map[string]any{
		"total": len(results), "succeeded": okCount, "failed": len(results) - okCount, "items": results,
	})
}

// BatchIngest 批量数据回传（部分失败）。
func (h *Handler) BatchIngest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []struct {
			WindowID      string `json:"window_id"`
			ReceivedCount int64  `json:"received_count"`
			DriftMs       int64  `json:"drift_ms"`
			RuleVersion   string `json:"rule_version"`
		} `json:"items"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 200 {
		RespondError(w, domain.Validation("items 数量须在 1-200 之间"))
		return
	}
	payload := map[string]service.IngestInput{}
	for _, item := range in.Items {
		payload[item.WindowID] = service.IngestInput{
			ReceivedCount: item.ReceivedCount, DriftMs: item.DriftMs, RuleVersion: item.RuleVersion,
		}
	}
	results := h.svcs.Daily.BatchIngest(r.Context(), payload)
	okCount := 0
	for _, res := range results {
		if res.OK {
			okCount++
		}
	}
	RespondJSON(w, http.StatusOK, map[string]any{
		"total": len(results), "succeeded": okCount, "failed": len(results) - okCount, "items": results,
	})
}

// ---- 任务 ----

// ListTasks 分页查询任务。
func (h *Handler) ListTasks(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.TaskSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Tasks.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}

// taskAction 解析任务动作请求体。
type taskAction struct {
	Version  int64  `json:"version"`
	Assignee string `json:"assignee"`
	Note     string `json:"note"`
}

// AssignTask 派单。
func (h *Handler) AssignTask(w http.ResponseWriter, r *http.Request) {
	var in taskAction
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	t, err := h.svcs.Task.AssignTask(r.Context(), pathID(r, "id"), in.Assignee, in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, t)
}

// StartTask 开始任务。
func (h *Handler) StartTask(w http.ResponseWriter, r *http.Request) {
	var in taskAction
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	t, err := h.svcs.Task.StartTask(r.Context(), pathID(r, "id"), in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, t)
}

// CompleteTask 完成任务。
func (h *Handler) CompleteTask(w http.ResponseWriter, r *http.Request) {
	var in taskAction
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	t, err := h.svcs.Task.CompleteTask(r.Context(), pathID(r, "id"), in.Version, actorOf(r), in.Note)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, t)
}

// VerifyTask 核验任务。
func (h *Handler) VerifyTask(w http.ResponseWriter, r *http.Request) {
	var in taskAction
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	t, err := h.svcs.Task.VerifyTask(r.Context(), pathID(r, "id"), in.Version, actorOf(r))
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, t)
}

// CancelTask 取消任务。
func (h *Handler) CancelTask(w http.ResponseWriter, r *http.Request) {
	var in taskAction
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	t, err := h.svcs.Task.CancelTask(r.Context(), pathID(r, "id"), in.Version, actorOf(r), in.Note)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, t)
}

// WaiveMissing 豁免缺测区间。
func (h *Handler) WaiveMissing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int64  `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := decodeJSON(r, &in); err != nil {
		RespondError(w, err)
		return
	}
	m, err := h.svcs.Task.WaiveMissing(r.Context(), pathID(r, "id"), in.Version, actorOf(r), in.Reason)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, m)
}

// ListMissing 分页查询缺测区间。
func (h *Handler) ListMissing(w http.ResponseWriter, r *http.Request) {
	opts, err := parseListOpts(r, domain.MissingSortable)
	if err != nil {
		RespondError(w, err)
		return
	}
	p, err := h.repos.Missing.List(r.Context(), h.db, opts)
	if err != nil {
		RespondError(w, err)
		return
	}
	RespondJSON(w, http.StatusOK, p)
}
