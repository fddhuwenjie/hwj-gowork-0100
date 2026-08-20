package httpapi

import (
	"net/http"
)

// NewRouter 注册全部路由；未匹配的 GET 请求交由静态资源处理器。
func NewRouter(h *Handler, static http.Handler) *Router {
	mux := NewMux(static)

	// 健康检查与元信息
	mux.Handle("GET", "/healthz", h.Healthz)
	mux.Handle("GET", "/api/v1/rule-versions", h.RuleVersions)

	// 断面与区段
	mux.Handle("POST", "/api/v1/sections", h.CreateSection)
	mux.Handle("GET", "/api/v1/sections", h.ListSections)
	mux.Handle("GET", "/api/v1/sections/{id}", h.GetSection)
	mux.Handle("POST", "/api/v1/sections/{id}/transition", h.TransitionSection)
	mux.Handle("GET", "/api/v1/sections/{id}/overview", h.SectionOverview)
	mux.Handle("GET", "/api/v1/segments", h.SegmentSummary)

	// 采集仪
	mux.Handle("POST", "/api/v1/collectors", h.CreateCollector)
	mux.Handle("GET", "/api/v1/collectors", h.ListCollectors)
	mux.Handle("GET", "/api/v1/collectors/{id}", h.GetCollector)
	mux.Handle("POST", "/api/v1/collectors/{id}/drift", h.ReportDrift)
	mux.Handle("POST", "/api/v1/collectors/{id}/status", h.SetCollectorStatus)
	mux.Handle("GET", "/api/v1/collectors/{id}/drift-segments", h.CollectorDriftSegments)

	// 应变计与基线
	mux.Handle("POST", "/api/v1/gauges", h.InstallGauge)
	mux.Handle("GET", "/api/v1/gauges", h.ListGauges)
	mux.Handle("GET", "/api/v1/gauges/{id}", h.GetGauge)
	mux.Handle("POST", "/api/v1/gauges/{id}/transition", h.TransitionGauge)
	mux.Handle("POST", "/api/v1/gauges/{id}/baselines", h.AddBaseline)
	mux.Handle("GET", "/api/v1/gauges/{id}/baselines", h.ListGaugeBaselines)
	mux.Handle("GET", "/api/v1/baselines", h.ListBaselines)

	// 采样窗口、数据回传与环境参数
	mux.Handle("POST", "/api/v1/windows", h.CreateWindow)
	mux.Handle("GET", "/api/v1/windows", h.ListWindows)
	mux.Handle("GET", "/api/v1/windows/{id}", h.GetWindow)
	mux.Handle("POST", "/api/v1/windows/{id}/ingest", h.IngestWindow)
	mux.Handle("POST", "/api/v1/windows/{id}/env", h.AttachEnv)
	mux.Handle("GET", "/api/v1/env-records", h.ListEnvRecords)

	// 缺测区间与异常事件
	mux.Handle("GET", "/api/v1/missing-intervals", h.ListMissing)
	mux.Handle("POST", "/api/v1/missing-intervals/{id}/waive", h.WaiveMissing)
	mux.Handle("POST", "/api/v1/anomalies", h.CreateAnomaly)
	mux.Handle("GET", "/api/v1/anomalies", h.ListAnomalies)
	mux.Handle("GET", "/api/v1/anomalies/{id}", h.GetAnomaly)
	mux.Handle("POST", "/api/v1/anomalies/{id}/transition", h.TransitionAnomaly)

	// 批量操作（部分失败）
	mux.Handle("POST", "/api/v1/batch/anomalies:acknowledge", h.BatchAcknowledge)
	mux.Handle("POST", "/api/v1/batch/windows:ingest", h.BatchIngest)

	// 任务
	mux.Handle("GET", "/api/v1/tasks", h.ListTasks)
	mux.Handle("POST", "/api/v1/tasks/{id}/assign", h.AssignTask)
	mux.Handle("POST", "/api/v1/tasks/{id}/start", h.StartTask)
	mux.Handle("POST", "/api/v1/tasks/{id}/complete", h.CompleteTask)
	mux.Handle("POST", "/api/v1/tasks/{id}/verify", h.VerifyTask)
	mux.Handle("POST", "/api/v1/tasks/{id}/cancel", h.CancelTask)

	// 质量核查与复核归档
	mux.Handle("POST", "/api/v1/quality-checks", h.RunQualityCheck)
	mux.Handle("GET", "/api/v1/quality-checks", h.ListQualityChecks)
	mux.Handle("GET", "/api/v1/quality-checks/{id}", h.GetQualityCheck)
	mux.Handle("POST", "/api/v1/quality-checks/{id}/reviews", h.SubmitReview)
	mux.Handle("POST", "/api/v1/quality-checks/{id}/archive", h.ArchiveQualityCheck)
	mux.Handle("GET", "/api/v1/quality-batches", h.QualityBatches)

	// 派生查询
	mux.Handle("GET", "/api/v1/queries/risk-gauges", h.RiskGauges)
	mux.Handle("GET", "/api/v1/queries/drift-segments", h.DriftSegments)

	// 后台任务与审计
	mux.Handle("POST", "/api/v1/jobs", h.EnqueueJob)
	mux.Handle("GET", "/api/v1/jobs", h.ListJobs)
	mux.Handle("GET", "/api/v1/audit-records", h.ListAuditRecords)

	return mux
}
