package domain

import "testing"

// TestEnvRangeBoundary 验证环境阈值边界为闭区间：
// 取值正好等于上下限时仍属正常（InRange=true），仅真正越界——
// 严格低于下限或严格高于上限——才判超范围（InRange=false）。
// 对应 R3：上限与下限本身均属有效值。
func TestEnvRangeBoundary(t *testing.T) {
	rule, err := GetRuleSet("v2.0")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		temp    float64
		hum     float64
		wind    float64
		inRange bool
	}{
		// 温度边界：上下限均有效
		{"温度等于下限", rule.TempMin, 50, 10, true},
		{"温度等于上限", rule.TempMax, 50, 10, true},
		{"温度略低于上限仍正常", rule.TempMax - 0.01, 50, 10, true},
		{"温度略高于下限仍正常", rule.TempMin + 0.01, 50, 10, true},
		{"温度略高于上限为越界", rule.TempMax + 0.01, 50, 10, false},
		{"温度略低于下限为越界", rule.TempMin - 0.01, 50, 10, false},
		// 湿度边界：上下限均有效
		{"湿度等于下限", 25, rule.HumidityMin, 10, true},
		{"湿度等于上限", 25, rule.HumidityMax, 10, true},
		{"湿度略高于上限为越界", 25, rule.HumidityMax + 0.01, 10, false},
		{"湿度略低于下限为越界", 25, rule.HumidityMin - 0.01, 10, false},
		// 风速边界：上限有效（≤ WindMax）
		{"风速等于上限", 25, 50, rule.WindMax, true},
		{"风速略高于上限为越界", 25, 50, rule.WindMax + 0.01, false},
		{"风速为零仍正常", 25, 50, 0, true},
		{"风速为负为越界", 25, 50, -0.01, false},
		// 组合
		{"全在中段", 25, 50, 10, true},
		{"三者同时取上限仍正常", rule.TempMax, rule.HumidityMax, rule.WindMax, true},
		{"三者同时取下限仍正常", rule.TempMin, rule.HumidityMin, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := &EnvRecord{Temperature: c.temp, Humidity: c.hum, WindSpeed: c.wind}
			rec.EvaluateRange(rule)
			if rec.InRange != c.inRange {
				t.Fatalf("温度=%.2f 湿度=%.2f 风速=%.2f 期望 in_range=%v, got %v",
					c.temp, c.hum, c.wind, c.inRange, rec.InRange)
			}
		})
	}
}
