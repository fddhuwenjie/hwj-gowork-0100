package domain

import "fmt"

// RuleSet 为一套版本化的核查规则阈值。
// 规则版本随质量核查记录持久化，保证历史核查结论可回溯。
type RuleSet struct {
	Version         string  `json:"version"`
	Description     string  `json:"description"`
	MissingRateMax  float64 `json:"missing_rate_max"` // R2: 缺失率阈值，超过必须复测
	TempMin         float64 `json:"temp_min"`         // R3: 环境温度下限
	TempMax         float64 `json:"temp_max"`         // R3: 环境温度上限
	HumidityMin     float64 `json:"humidity_min"`
	HumidityMax     float64 `json:"humidity_max"`
	WindMax         float64 `json:"wind_max"`
	PassScore       float64 `json:"pass_score"` // 核查通过分数线
}

// ruleSets 为系统内置规则版本表。
var ruleSets = map[string]RuleSet{
	"v1.0": {
		Version:        "v1.0",
		Description:    "初始规则：缺失率 5%，温度 -20~60℃，湿度 0~100%，风速 ≤40m/s",
		MissingRateMax: 0.05,
		TempMin:        -20, TempMax: 60,
		HumidityMin: 0, HumidityMax: 100,
		WindMax:   40,
		PassScore: 80,
	},
	"v2.0": {
		Version:        "v2.0",
		Description:    "加严规则：缺失率 2%，温度 -10~50℃，湿度 10~90%，风速 ≤30m/s",
		MissingRateMax: 0.02,
		TempMin:        -10, TempMax: 50,
		HumidityMin: 10, HumidityMax: 90,
		WindMax:   30,
		PassScore: 85,
	},
}

// DefaultRuleVersion 为当前默认规则版本。
const DefaultRuleVersion = "v2.0"

// GetRuleSet 按版本号获取规则集，未知版本返回错误。
func GetRuleSet(version string) (RuleSet, error) {
	if version == "" {
		version = DefaultRuleVersion
	}
	rs, ok := ruleSets[version]
	if !ok {
		return RuleSet{}, Validation("未知规则版本: " + version)
	}
	return rs, nil
}

// RuleVersions 返回全部可用规则版本（稳定排序）。
func RuleVersions() []RuleSet {
	out := make([]RuleSet, 0, len(ruleSets))
	for _, v := range []string{"v1.0", "v2.0"} {
		out = append(out, ruleSets[v])
	}
	return out
}

// 跨实体规则编号说明：
// R1  应变计初始零点必须标定后方可进入在测状态（gauge.Transition 强制）。
// R2  窗口缺失率超过阈值必须生成缺测区间并发起复测任务。
// R3  环境参数超范围的数据窗口必须标记 OUT_OF_RANGE 并生成环境异常。
// R4  存在未闭环异常的应变计禁止纳入质量评估批次。
// R5  质量核查归档要求关联异常全部 CLOSED 且复核任务完结。
// R6  采集仪时钟漂移超阈值的数据段须统计并可查询，核查时单独扣分。
// R7  缺测区间仅当复测任务完成后方可关闭。
// R8  同一应变计基线版本号唯一且递增，新基线自动成为当前基线。
// R9  断面处于非 ACTIVE 状态时禁止安装新应变计或创建采样窗口。
// R10 复测窗口的起始时间必须晚于原窗口结束时间，保证复测时序合法。

// EvaluateWindow 依据规则集对窗口进行质量评估，
// 返回得分（0-100）与问题项列表。供质量核查与自动核查任务共用。
func EvaluateWindow(rule RuleSet, w *SamplingWindow, env *EnvRecord, driftThresholdMs int64) (float64, []QualityIssue) {
	score := 100.0
	var issues []QualityIssue
	// R2: 缺失率
	if w.MissingRate > rule.MissingRateMax {
		over := w.MissingRate - rule.MissingRateMax
		penalty := over * 400
		if penalty > 50 {
			penalty = 50
		}
		score -= penalty
		issues = append(issues, QualityIssue{
			Rule: "R2", Level: "ERROR",
			Message: fmt.Sprintf("缺失率 %.2f%% 超过阈值 %.2f%%", w.MissingRate*100, rule.MissingRateMax*100),
		})
	}
	// R3: 环境参数
	if env != nil && !env.InRange {
		score -= 15
		issues = append(issues, QualityIssue{
			Rule: "R3", Level: "WARN",
			Message: fmt.Sprintf("环境参数超范围: 温度 %.1f 湿度 %.1f 风速 %.1f", env.Temperature, env.Humidity, env.WindSpeed),
		})
	}
	// R6: 时钟漂移
	if abs64(w.DriftMs) > driftThresholdMs {
		score -= 20
		issues = append(issues, QualityIssue{
			Rule: "R6", Level: "WARN",
			Message: fmt.Sprintf("时钟漂移 %dms 超过阈值 %dms", w.DriftMs, driftThresholdMs),
		})
	}
	if score < 0 {
		score = 0
	}
	return score, issues
}
