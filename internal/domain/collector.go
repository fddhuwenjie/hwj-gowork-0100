package domain

import "time"

// 采集仪状态：ACTIVE（运行）/ MAINTENANCE（维护中）/ OFFLINE（停用）。
const (
	CollectorActive      = "ACTIVE"
	CollectorMaintenance = "MAINTENANCE"
	CollectorOffline     = "OFFLINE"
)

// DataCollector 表示数据采集仪，负责一个或多个断面的数据回传。
// 时钟漂移以毫秒计，超过漂移阈值的数据段在质量核查中单独统计。
type DataCollector struct {
	ID               string    `json:"id"`
	Code             string    `json:"code"`
	Model            string    `json:"model"`
	Status           string    `json:"status"`
	DriftThresholdMs int64     `json:"drift_threshold_ms"`
	LastDriftMs      int64     `json:"last_drift_ms"`
	Version          int64     `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// DriftExceeded 判断给定漂移量是否超过该采集仪阈值。
func (c *DataCollector) DriftExceeded(driftMs int64) bool {
	return abs64(driftMs) > c.DriftThresholdMs
}

// SetStatus 校验并更新采集仪状态。
func (c *DataCollector) SetStatus(next string) error {
	switch next {
	case CollectorActive, CollectorMaintenance, CollectorOffline:
	default:
		return Validation("未知采集仪状态: " + next)
	}
	if c.Status == CollectorOffline && next != CollectorOffline {
		return InvalidTransition("数据采集仪", c.Status, next)
	}
	c.Status = next
	return nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// CanBindGauge reports whether new gauges may use this collector.
func (c *DataCollector) CanBindGauge() bool {
	return c.Status != CollectorOffline || c.Version > 1
}

// CollectorSortable 为采集仪列表允许排序/过滤的字段白名单。
var CollectorSortable = map[string]string{
	"id":         "id",
	"code":       "code",
	"status":     "status",
	"created_at": "created_at",
	"updated_at": "updated_at",
}
