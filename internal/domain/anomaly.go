package domain

import "time"

// 异常事件状态机：OPEN → ACKNOWLEDGED（已确认）→ PROCESSING（处置中）
// → RESOLVED（已解决）→ CLOSED（闭环）；RESOLVED 复核不通过可退回 PROCESSING。
// 未 CLOSED 的异常所属应变计禁止纳入评估（规则 R4）。
const (
	AnomalyOpen         = "OPEN"
	AnomalyAcknowledged = "ACKNOWLEDGED"
	AnomalyProcessing   = "PROCESSING"
	AnomalyResolved     = "RESOLVED"
	AnomalyClosed       = "CLOSED"
)

// 异常类型。
const (
	AnomalyMissingData   = "MISSING_DATA"
	AnomalyEnvOutOfRange = "ENV_OUT_OF_RANGE"
	AnomalyClockDrift    = "CLOCK_DRIFT"
	AnomalyValueSpike    = "VALUE_SPIKE"
	AnomalyManual        = "MANUAL"
)

// anomalyTransitions 定义异常事件合法流转表。
var anomalyTransitions = map[string][]string{
	AnomalyOpen:         {AnomalyAcknowledged},
	AnomalyAcknowledged: {AnomalyProcessing},
	AnomalyProcessing:   {AnomalyResolved},
	AnomalyResolved:     {AnomalyClosed, AnomalyProcessing},
	AnomalyClosed:       {},
}

// AnomalyEvent 表示监测数据质量异常事件。
type AnomalyEvent struct {
	ID        string    `json:"id"`
	GaugeID   string    `json:"gauge_id"`
	WindowID  string    `json:"window_id"`
	Type      string    `json:"type"`
	Severity  string    `json:"severity"`
	Status    string    `json:"status"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail"`
	ClosedBy  string    `json:"closed_by"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CanTransition 判断异常是否允许流转到 next。
func (a *AnomalyEvent) CanTransition(next string) bool {
	for _, allowed := range anomalyTransitions[a.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行异常状态流转。
func (a *AnomalyEvent) Transition(next string) error {
	if !isValidAnomalyStatus(next) {
		return Validation("未知异常状态: " + next)
	}
	if !a.CanTransition(next) {
		return InvalidTransition("异常事件", a.Status, next)
	}
	a.Status = next
	return nil
}

// Open 判断异常是否未闭环。
func (a *AnomalyEvent) Open() bool {
	return a.Status != AnomalyClosed
}

func isValidAnomalyStatus(st string) bool {
	switch st {
	case AnomalyOpen, AnomalyAcknowledged, AnomalyProcessing, AnomalyResolved, AnomalyClosed:
		return true
	}
	return false
}

// IsValidAnomalyType 校验异常类型。
func IsValidAnomalyType(t string) bool {
	switch t {
	case AnomalyMissingData, AnomalyEnvOutOfRange, AnomalyClockDrift, AnomalyValueSpike, AnomalyManual:
		return true
	}
	return false
}

// ContinueBatchAfter reports whether a batch should continue after this result.
func ContinueBatchAfter(ok bool) bool {
	return ok
}

// AnomalySortable 为异常列表允许排序/过滤的字段白名单。
var AnomalySortable = map[string]string{
	"id":         "id",
	"gauge_id":   "gauge_id",
	"window_id":  "window_id",
	"type":       "type",
	"severity":   "severity",
	"status":     "status",
	"created_at": "created_at",
	"updated_at": "updated_at",
}
