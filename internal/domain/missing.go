package domain

import "time"

// 缺测区间状态机：OPEN（待复测）→ RETESTING（复测中）→ RESOLVED（复测完成）；
// OPEN 也可经审批转为 WAIVED（豁免）。
const (
	MissingOpen      = "OPEN"
	MissingRetesting = "RETESTING"
	MissingResolved  = "RESOLVED"
	MissingWaived    = "WAIVED"
)

// missingTransitions 定义缺测区间合法流转表。
var missingTransitions = map[string][]string{
	MissingOpen:      {MissingRetesting, MissingWaived},
	MissingRetesting: {MissingResolved, MissingOpen},
	MissingResolved:  {},
	MissingWaived:    {},
}

// MissingInterval 表示某应变计在一段窗口内的数据缺测区间。
// 缺失率超过阈值时必须复测（规则 R2），复测完成前禁止转为 RESOLVED。
type MissingInterval struct {
	ID           string    `json:"id"`
	GaugeID      string    `json:"gauge_id"`
	WindowID     string    `json:"window_id"`
	StartAt      time.Time `json:"start_at"`
	EndAt        time.Time `json:"end_at"`
	MissingRate  float64   `json:"missing_rate"`
	Status       string    `json:"status"`
	RetestTaskID string    `json:"retest_task_id"`
	Version      int64     `json:"version"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CanTransition 判断缺测区间是否允许流转到 next。
func (m *MissingInterval) CanTransition(next string) bool {
	for _, allowed := range missingTransitions[m.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行缺测区间状态流转。
// 规则 R7：RETESTING→RESOLVED 要求关联复测任务已完成（由服务层校验后传入 retestDone）。
func (m *MissingInterval) Transition(next string, retestDone bool) error {
	if !isValidMissingStatus(next) {
		return Validation("未知缺测区间状态: " + next)
	}
	if !m.CanTransition(next) {
		return InvalidTransition("缺测区间", m.Status, next)
	}
	if next == MissingResolved && !retestDone {
		return RuleViolation("R7", "复测任务未完成，缺测区间禁止关闭")
	}
	m.Status = next
	return nil
}

func isValidMissingStatus(st string) bool {
	switch st {
	case MissingOpen, MissingRetesting, MissingResolved, MissingWaived:
		return true
	}
	return false
}

// Unresolved 判断该缺测区间是否尚未复测完成。
func (m *MissingInterval) Unresolved() bool {
	return m.Status == MissingOpen || m.Status == MissingRetesting
}

// MissingSortable 为缺测区间列表允许排序/过滤的字段白名单。
var MissingSortable = map[string]string{
	"id":           "id",
	"gauge_id":     "gauge_id",
	"window_id":    "window_id",
	"status":       "status",
	"missing_rate": "missing_rate",
	"end_at":       "end_at",
	"created_at":   "created_at",
}
