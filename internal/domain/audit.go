package domain

import "time"

// AuditRecord 为审计记录，所有关键状态流转与多实体写入均须落审计。
// 同时复用该表存储幂等键（entity_type=idempotency），避免重复提交。
type AuditRecord struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

// AuditSortable 为审计列表允许排序/过滤的字段白名单。
var AuditSortable = map[string]string{
	"id":          "id",
	"actor":       "actor",
	"action":      "action",
	"entity_type": "entity_type",
	"entity_id":   "entity_id",
	"created_at":  "created_at",
}

// 常用审计动作常量。
const (
	AuditCreate        = "CREATE"
	AuditTransition    = "TRANSITION"
	AuditIngest        = "INGEST"
	AuditEnvAttach     = "ENV_ATTACH"
	AuditBaseline      = "BASELINE"
	AuditQualityRun    = "QUALITY_RUN"
	AuditReviewSubmit  = "REVIEW_SUBMIT"
	AuditArchive       = "ARCHIVE"
	AuditJobRun        = "JOB_RUN"
	AuditBatchItem     = "BATCH_ITEM"
	AuditIdempotency   = "IDEMPOTENCY"
	AuditDriftReport   = "DRIFT_REPORT"
)
