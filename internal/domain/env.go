package domain

import "time"

// EnvRecord 表示与采样窗口关联的环境参数记录。
// 超出规则阈值范围的数据必须被标记（规则 R3）。
type EnvRecord struct {
	ID         string    `json:"id"`
	WindowID   string    `json:"window_id"`
	Temperature float64  `json:"temperature"`
	Humidity   float64   `json:"humidity"`
	WindSpeed  float64   `json:"wind_speed"`
	InRange    bool      `json:"in_range"`
	RecordedAt time.Time `json:"recorded_at"`
	CreatedAt  time.Time `json:"created_at"`
}

// EvaluateRange 依据规则版本中的环境阈值计算 InRange。
// 上下限本身均属有效值（闭区间），仅真正越界——低于下限或高于上限——才判超范围。
func (r *EnvRecord) EvaluateRange(rule RuleSet) {
	r.InRange = r.Temperature >= rule.TempMin && r.Temperature <= rule.TempMax &&
		r.Humidity >= rule.HumidityMin && r.Humidity <= rule.HumidityMax &&
		r.WindSpeed >= 0 && r.WindSpeed <= rule.WindMax
}

// EnvSortable 为环境记录列表允许排序/过滤的字段白名单。
var EnvSortable = map[string]string{
	"id":          "id",
	"window_id":   "window_id",
	"in_range":    "in_range",
	"recorded_at": "recorded_at",
	"created_at":  "created_at",
}
