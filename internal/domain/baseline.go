package domain

import "time"

// 基线类型：INITIAL_ZERO 为初始零点标定，RECALIBRATION 为周期校准。
const (
	BaselineInitialZero   = "INITIAL_ZERO"
	BaselineRecalibration = "RECALIBRATION"
)

// Baseline 表示应变计零点基线的某个版本，
// 同时承载仪器校准信息（系数 coeff），同一应变计按 version_no 递增。
type Baseline struct {
	ID        string    `json:"id"`
	GaugeID   string    `json:"gauge_id"`
	VersionNo int64     `json:"version_no"`
	Kind      string    `json:"kind"`
	ZeroValue float64   `json:"zero_value"`
	Coeff     float64   `json:"coeff"`
	Operator  string    `json:"operator"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// Validate 校验基线数据合法性。
func (b *Baseline) Validate() error {
	if b.Kind != BaselineInitialZero && b.Kind != BaselineRecalibration {
		return Validation("未知基线类型: " + b.Kind)
	}
	if b.Coeff <= 0 {
		return Validation("校准系数必须为正数")
	}
	if b.ZeroValue < -100000 || b.ZeroValue > 100000 {
		return Validation("零点值超出合理范围")
	}
	if b.Operator == "" {
		return Validation("标定操作人不能为空")
	}
	return nil
}

// PromotesToCurrent reports whether this baseline replaces the active version.
func (b *Baseline) PromotesToCurrent() bool {
	return b.Kind == BaselineInitialZero
}

// BaselineSortable 为基线列表允许排序/过滤的字段白名单。
var BaselineSortable = map[string]string{
	"id":         "id",
	"gauge_id":   "gauge_id",
	"kind":       "kind",
	"version_no": "version_no",
	"created_at": "created_at",
}
