package domain

import "time"

// 质量核查主流程状态机（6 个合法状态）：
// PENDING（待核查）→ EVALUATING（评估中）→ FLAGGED（存在疑点）→ REVIEWING（人工复核中）
// → CONFIRMED（结论确认）→ ARCHIVED（归档）；
// EVALUATING 未发现疑点可直接 → CONFIRMED。
// 归档要求关联异常全部闭环（规则 R5，服务层校验）。
const (
	QualityPending     = "PENDING"
	QualityEvaluating  = "EVALUATING"
	QualityFlagged     = "FLAGGED"
	QualityReviewing   = "REVIEWING"
	QualityConfirmed   = "CONFIRMED"
	QualityArchived    = "ARCHIVED"
)

// qualityTransitions 定义质量核查合法流转表。
var qualityTransitions = map[string][]string{
	QualityPending:    {QualityEvaluating},
	QualityEvaluating: {QualityFlagged, QualityConfirmed},
	QualityFlagged:    {QualityReviewing},
	QualityReviewing:  {QualityConfirmed, QualityFlagged}, // 复核可退回补充核查
	QualityConfirmed:  {QualityArchived},
	QualityArchived:   {},
}

// QualityIssue 为核查发现的单条问题项。
type QualityIssue struct {
	Rule    string `json:"rule"`
	Message string `json:"message"`
	Level   string `json:"level"` // INFO/WARN/ERROR
}

// QualityCheck 表示一次质量核查记录，记录执行批次与规则版本。
type QualityCheck struct {
	ID          string         `json:"id"`
	BatchID     string         `json:"batch_id"`
	RuleVersion string         `json:"rule_version"`
	TargetType  string         `json:"target_type"` // window / section / gauge
	TargetID    string         `json:"target_id"`
	Status      string         `json:"status"`
	Score       float64        `json:"score"`
	Issues      []QualityIssue `json:"issues"`
	Conclusion  string         `json:"conclusion"`
	Version     int64          `json:"version"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// CanTransition 判断核查记录是否允许流转到 next。
func (q *QualityCheck) CanTransition(next string) bool {
	for _, allowed := range qualityTransitions[q.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行核查状态流转（不含跨实体规则，由服务层校验）。
func (q *QualityCheck) Transition(next string) error {
	if !isValidQualityStatus(next) {
		return Validation("未知核查状态: " + next)
	}
	if !q.CanTransition(next) {
		return InvalidTransition("质量核查", q.Status, next)
	}
	q.Status = next
	return nil
}

func isValidQualityStatus(st string) bool {
	switch st {
	case QualityPending, QualityEvaluating, QualityFlagged,
		QualityReviewing, QualityConfirmed, QualityArchived:
		return true
	}
	return false
}

// IsValidQualityTarget 校验核查对象类型。
func IsValidQualityTarget(t string) bool {
	switch t {
	case "window", "section", "gauge":
		return true
	}
	return false
}

// QualitySortable 为核查列表允许排序/过滤的字段白名单。
var QualitySortable = map[string]string{
	"id":           "id",
	"batch_id":     "batch_id",
	"rule_version": "rule_version",
	"target_type":  "target_type",
	"target_id":    "target_id",
	"status":       "status",
	"score":        "score",
	"created_at":   "created_at",
	"updated_at":   "updated_at",
}

// BatchSummary 为执行批次汇总（派生查询结果）。
type BatchSummary struct {
	BatchID     string  `json:"batch_id"`
	RuleVersion string  `json:"rule_version"`
	Total       int64   `json:"total"`
	Flagged     int64   `json:"flagged"`
	Confirmed   int64   `json:"confirmed"`
	Archived    int64   `json:"archived"`
	AvgScore    float64 `json:"avg_score"`
}
