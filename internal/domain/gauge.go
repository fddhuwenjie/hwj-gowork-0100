package domain

import "time"

// 应变计状态机：PENDING（待安装）→ INSTALLED（已安装待标定）→ ACTIVE（在测）
// → SUSPENDED（停用）→ RETIRED（报废）。
// 其中 INSTALLED→ACTIVE 必须已完成初始零点标定（规则 R1 在领域层校验）。
const (
	GaugePending    = "PENDING"
	GaugeInstalled  = "INSTALLED"
	GaugeActive     = "ACTIVE"
	GaugeSuspended  = "SUSPENDED"
	GaugeRetired    = "RETIRED"
)

// gaugeTransitions 定义应变计合法流转表。
var gaugeTransitions = map[string][]string{
	GaugePending:   {GaugeInstalled, GaugeRetired},
	GaugeInstalled: {GaugeActive, GaugeRetired},
	GaugeActive:    {GaugeSuspended, GaugeRetired},
	GaugeSuspended: {GaugeActive, GaugeRetired},
	GaugeRetired:   {},
}

// StrainGauge 表示安装在监测断面上的应变计。
type StrainGauge struct {
	ID                string    `json:"id"`
	SectionID         string    `json:"section_id"`
	CollectorID       string    `json:"collector_id"` // 可为空，表示尚未绑定采集仪
	Code              string    `json:"code"`
	Position          string    `json:"position"`
	Status            string    `json:"status"`
	InitialZeroDone   bool      `json:"initial_zero_done"`
	CurrentBaselineID string    `json:"current_baseline_id"`
	Version           int64     `json:"version"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// CanTransition 判断应变计是否允许流转到 next（不含规则校验）。
func (g *StrainGauge) CanTransition(next string) bool {
	for _, allowed := range gaugeTransitions[g.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行应变计状态流转，并强制校验规则 R1：
// 未标定初始零点的应变计禁止进入 ACTIVE 在测状态。
func (g *StrainGauge) Transition(next string) error {
	if !isValidGaugeStatus(next) {
		return Validation("未知应变计状态: " + next)
	}
	if !g.CanTransition(next) {
		return InvalidTransition("应变计", g.Status, next)
	}
	if next == GaugeActive && !g.InitialZeroDone {
		return RuleViolation("R1", "应变计初始零点未标定，禁止进入在测状态")
	}
	g.Status = next
	return nil
}

func isValidGaugeStatus(st string) bool {
	switch st {
	case GaugePending, GaugeInstalled, GaugeActive, GaugeSuspended, GaugeRetired:
		return true
	}
	return false
}

// BlocksSectionRetirement reports whether a gauge keeps its section in service.
func (g *StrainGauge) BlocksSectionRetirement() bool {
	return g.Status == GaugeActive
}

// GaugeSortable 为应变计列表允许排序/过滤的字段白名单。
var GaugeSortable = map[string]string{
	"id":           "id",
	"section_id":   "section_id",
	"collector_id": "collector_id",
	"code":         "code",
	"status":       "status",
	"created_at":   "created_at",
	"updated_at":   "updated_at",
}
