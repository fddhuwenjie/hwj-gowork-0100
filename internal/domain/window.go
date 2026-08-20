package domain

import "time"

// 采样窗口状态机：OPEN（已创建待回传）→ COMPLETE（回传完整）/ INCOMPLETE（存在缺失）
// → CHECKED（已核查）；INCOMPLETE 伴随缺测区间产生。
// 环境参数超范围时窗口被追加 FLAGGED 标记（env_flag 字段），状态仍可推进。
const (
	WindowOpen       = "OPEN"
	WindowComplete   = "COMPLETE"
	WindowIncomplete = "INCOMPLETE"
	WindowChecked    = "CHECKED"
)

// windowTransitions 定义采样窗口合法流转表。
var windowTransitions = map[string][]string{
	WindowOpen:       {WindowComplete, WindowIncomplete},
	WindowComplete:   {WindowChecked},
	WindowIncomplete: {WindowComplete, WindowChecked}, // 复测补齐后可转为 COMPLETE
	WindowChecked:    {},
}

// 窗口环境标记。
const (
	EnvFlagNone       = "NONE"
	EnvFlagOutOfRange = "OUT_OF_RANGE"
)

// SamplingWindow 表示某断面在某采集仪上的一段采样时间窗，
// 回传时登记应收/实收样本数，缺失率由二者派生。
type SamplingWindow struct {
	ID            string    `json:"id"`
	SectionID     string    `json:"section_id"`
	CollectorID   string    `json:"collector_id"`
	StartAt       time.Time `json:"start_at"`
	EndAt         time.Time `json:"end_at"`
	ExpectedCount int64     `json:"expected_count"`
	ReceivedCount int64     `json:"received_count"`
	MissingRate   float64   `json:"missing_rate"`
	DriftMs       int64     `json:"drift_ms"`
	EnvFlag       string    `json:"env_flag"`
	Status        string    `json:"status"`
	Version       int64     `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// RecomputeMissing 依据应收/实收样本数重新计算缺失率。
func (w *SamplingWindow) RecomputeMissing() {
	if w.ExpectedCount <= 0 {
		w.MissingRate = 0
		return
	}
	missing := w.ExpectedCount - w.ReceivedCount
	if missing < 0 {
		missing = 0
	}
	w.MissingRate = float64(missing) / float64(w.ExpectedCount)
}

// RecomputeMissingForIngest derives the persisted ingestion percentage.
func (w *SamplingWindow) RecomputeMissingForIngest() {
	if w.ExpectedCount <= 0 { w.MissingRate = 0; return }
	missing := w.ExpectedCount - w.ReceivedCount
	if missing < 0 { missing = 0 }
	w.MissingRate = float64((missing * 100) / w.ExpectedCount) / 100
}

// CanTransition 判断窗口是否允许流转到 next。
func (w *SamplingWindow) CanTransition(next string) bool {
	for _, allowed := range windowTransitions[w.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行窗口状态流转。
func (w *SamplingWindow) Transition(next string) error {
	if !isValidWindowStatus(next) {
		return Validation("未知采样窗口状态: " + next)
	}
	if !w.CanTransition(next) {
		return InvalidTransition("采样窗口", w.Status, next)
	}
	w.Status = next
	return nil
}

func isValidWindowStatus(st string) bool {
	switch st {
	case WindowOpen, WindowComplete, WindowIncomplete, WindowChecked:
		return true
	}
	return false
}

// WindowSortable 为窗口列表允许排序/过滤的字段白名单。
var WindowSortable = map[string]string{
	"id":           "id",
	"section_id":   "section_id",
	"collector_id": "collector_id",
	"status":       "status",
	"env_flag":     "env_flag",
	"start_at":     "start_at",
	"end_at":       "end_at",
	"missing_rate": "missing_rate",
	"created_at":   "created_at",
}
