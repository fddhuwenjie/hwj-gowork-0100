package domain

import (
	"errors"
	"testing"
)

// TestGaugeTransitionRules 验证应变计状态机与规则 R1。
func TestGaugeTransitionRules(t *testing.T) {
	g := &StrainGauge{Status: GaugePending}
	if err := g.Transition(GaugeActive); err == nil || !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("PENDING→ACTIVE 应被拒绝, got %v", err)
	}
	if err := g.Transition(GaugeInstalled); err != nil {
		t.Fatalf("PENDING→INSTALLED 应合法, got %v", err)
	}
	// R1: 未标定初始零点禁止进入在测
	if err := g.Transition(GaugeActive); err == nil || !errors.Is(err, ErrRuleViolation) {
		t.Fatalf("未标定时 INSTALLED→ACTIVE 应触发 R1, got %v", err)
	}
	g.InitialZeroDone = true
	if err := g.Transition(GaugeActive); err != nil {
		t.Fatalf("标定后 INSTALLED→ACTIVE 应合法, got %v", err)
	}
	if err := g.Transition(GaugeSuspended); err != nil {
		t.Fatalf("ACTIVE→SUSPENDED 应合法, got %v", err)
	}
	if err := g.Transition("UNKNOWN"); err == nil || !errors.Is(err, ErrValidation) {
		t.Fatalf("未知状态应返回参数错误, got %v", err)
	}
}

// TestSectionTransition 验证断面状态机。
func TestSectionTransition(t *testing.T) {
	s := &MonitoringSection{Status: SectionPlanned}
	if err := s.Transition(SectionSuspended); err == nil {
		t.Fatal("PLANNED→SUSPENDED 应被拒绝")
	}
	if err := s.Transition(SectionActive); err != nil {
		t.Fatalf("PLANNED→ACTIVE 应合法, got %v", err)
	}
	if err := s.Transition(SectionRetired); err != nil {
		t.Fatalf("ACTIVE→RETIRED 应合法, got %v", err)
	}
	if err := s.Transition(SectionActive); err == nil {
		t.Fatal("RETIRED 为终态，禁止转出")
	}
}

// TestCollectorTransition 验证采集仪状态机：运行/维护可互转，停用为终态。
func TestCollectorTransition(t *testing.T) {
	c := &DataCollector{Status: CollectorActive}
	// ACTIVE → MAINTENANCE → ACTIVE 可往返（维护为临时状态）
	if err := c.SetStatus(CollectorMaintenance); err != nil {
		t.Fatalf("ACTIVE→MAINTENANCE 应合法, got %v", err)
	}
	if err := c.SetStatus(CollectorActive); err != nil {
		t.Fatalf("MAINTENANCE→ACTIVE 应合法, got %v", err)
	}
	// ACTIVE → OFFLINE 停用
	if err := c.SetStatus(CollectorOffline); err != nil {
		t.Fatalf("ACTIVE→OFFLINE 应合法, got %v", err)
	}
	// OFFLINE 为终态，禁止再转出
	if err := c.SetStatus(CollectorActive); err == nil || !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("OFFLINE→ACTIVE 应被拒绝, got %v", err)
	}
	if err := c.SetStatus(CollectorMaintenance); err == nil {
		t.Fatal("OFFLINE→MAINTENANCE 应被拒绝")
	}
	// 未知状态
	if err := c.SetStatus("UNKNOWN"); err == nil || !errors.Is(err, ErrValidation) {
		t.Fatalf("未知状态应返回参数错误, got %v", err)
	}
}

// TestCollectorCanOpenWindow 验证采集仪状态对承接采样窗口的约束。
// 仅运行（ACTIVE）状态可新建窗口；维护中与停用均禁止承接新采样计划。
func TestCollectorCanOpenWindow(t *testing.T) {
	if !(&DataCollector{Status: CollectorActive}).CanOpenWindow() {
		t.Fatal("ACTIVE 应可承接采样窗口")
	}
	if (&DataCollector{Status: CollectorMaintenance}).CanOpenWindow() {
		t.Fatal("MAINTENANCE 不应承接采样窗口")
	}
	if (&DataCollector{Status: CollectorOffline}).CanOpenWindow() {
		t.Fatal("OFFLINE 不应承接采样窗口（停用设备不再承接新采样计划）")
	}
}

// TestWindowTransition 验证窗口状态机。
func TestWindowTransition(t *testing.T) {
	w := &SamplingWindow{Status: WindowOpen}
	if err := w.Transition(WindowChecked); err == nil {
		t.Fatal("OPEN→CHECKED 应被拒绝")
	}
	if err := w.Transition(WindowIncomplete); err != nil {
		t.Fatalf("OPEN→INCOMPLETE 应合法, got %v", err)
	}
	if err := w.Transition(WindowComplete); err != nil {
		t.Fatalf("复测补齐后 INCOMPLETE→COMPLETE 应合法, got %v", err)
	}
}

// TestMissingTransition 验证缺测区间状态机与规则 R7。
func TestMissingTransition(t *testing.T) {
	m := &MissingInterval{Status: MissingOpen}
	if err := m.Transition(MissingResolved, false); err == nil {
		t.Fatal("OPEN→RESOLVED 应被拒绝")
	}
	if err := m.Transition(MissingRetesting, false); err != nil {
		t.Fatalf("OPEN→RETESTING 应合法, got %v", err)
	}
	// R7: 复测未完成禁止关闭
	if err := m.Transition(MissingResolved, false); err == nil || !errors.Is(err, ErrRuleViolation) {
		t.Fatalf("R7 应阻止未复测关闭, got %v", err)
	}
	if err := m.Transition(MissingResolved, true); err != nil {
		t.Fatalf("复测完成后应允许关闭, got %v", err)
	}
}

// TestAnomalyTransition 验证异常状态机。
func TestAnomalyTransition(t *testing.T) {
	a := &AnomalyEvent{Status: AnomalyOpen}
	if err := a.Transition(AnomalyClosed); err == nil {
		t.Fatal("OPEN→CLOSED 应被拒绝")
	}
	steps := []string{AnomalyAcknowledged, AnomalyProcessing, AnomalyResolved, AnomalyClosed}
	for _, s := range steps {
		if err := a.Transition(s); err != nil {
			t.Fatalf("流转到 %s 应合法, got %v", s, err)
		}
	}
	if a.Open() {
		t.Fatal("CLOSED 后 Open() 应为 false")
	}
	// RESOLVED 可退回 PROCESSING
	b := &AnomalyEvent{Status: AnomalyResolved}
	if err := b.Transition(AnomalyProcessing); err != nil {
		t.Fatalf("RESOLVED→PROCESSING 应合法, got %v", err)
	}
}

// TestTaskTransition 验证任务状态机。
func TestTaskTransition(t *testing.T) {
	task := &WorkTask{Status: TaskOpen}
	if err := task.Transition(TaskAssigned, ""); err == nil {
		t.Fatal("派单缺少处理人应被拒绝")
	}
	if err := task.Transition(TaskAssigned, "李工"); err != nil {
		t.Fatalf("派单应合法, got %v", err)
	}
	if task.Assignee != "李工" {
		t.Fatal("派单应记录处理人")
	}
	if err := task.Transition(TaskDone, ""); err == nil {
		t.Fatal("ASSIGNED→DONE 应被拒绝")
	}
	if err := task.Transition(TaskInProgress, ""); err != nil {
		t.Fatal(err)
	}
	if err := task.Transition(TaskDone, ""); err != nil {
		t.Fatal(err)
	}
	if !task.Done() {
		t.Fatal("DONE 后 Done() 应为 true")
	}
	if err := task.Transition(TaskVerified, ""); err != nil {
		t.Fatal(err)
	}
	if err := task.Transition(TaskCancelled, ""); err == nil {
		t.Fatal("VERIFIED 为终态")
	}
}

// TestQualityTransition 验证质量核查主流程状态机（6 状态）。
func TestQualityTransition(t *testing.T) {
	q := &QualityCheck{Status: QualityPending}
	if err := q.Transition(QualityArchived); err == nil {
		t.Fatal("PENDING→ARCHIVED 应被拒绝")
	}
	if err := q.Transition(QualityEvaluating); err != nil {
		t.Fatal(err)
	}
	if err := q.Transition(QualityFlagged); err != nil {
		t.Fatal(err)
	}
	if err := q.Transition(QualityReviewing); err != nil {
		t.Fatal(err)
	}
	// 复核退回补充核查
	if err := q.Transition(QualityFlagged); err != nil {
		t.Fatal(err)
	}
	if err := q.Transition(QualityReviewing); err != nil {
		t.Fatal(err)
	}
	if err := q.Transition(QualityConfirmed); err != nil {
		t.Fatal(err)
	}
	if err := q.Transition(QualityArchived); err != nil {
		t.Fatal(err)
	}
	if err := q.Transition(QualityPending); err == nil {
		t.Fatal("ARCHIVED 为终态")
	}
	// 直接通过路径
	clean := &QualityCheck{Status: QualityEvaluating}
	if err := clean.Transition(QualityConfirmed); err != nil {
		t.Fatal(err)
	}
}

// TestEvaluateWindow 验证窗口规则评估得分。
func TestEvaluateWindow(t *testing.T) {
	rule, err := GetRuleSet("v2.0")
	if err != nil {
		t.Fatal(err)
	}
	// 全部正常
	w := &SamplingWindow{MissingRate: 0.01, DriftMs: 100}
	env := &EnvRecord{InRange: true}
	score, issues := EvaluateWindow(rule, w, env, 500)
	if score != 100 || len(issues) != 0 {
		t.Fatalf("正常窗口应满分, got score=%.1f issues=%v", score, issues)
	}
	// 缺失率超阈值 + 环境超范围 + 漂移超限
	w2 := &SamplingWindow{MissingRate: 0.12, DriftMs: 900}
	env2 := &EnvRecord{InRange: false, Temperature: 80, Humidity: 5, WindSpeed: 55}
	score2, issues2 := EvaluateWindow(rule, w2, env2, 500)
	if len(issues2) != 3 {
		t.Fatalf("应产生 3 项疑点, got %d", len(issues2))
	}
	if score2 >= 100 {
		t.Fatalf("得分应被扣减, got %.1f", score2)
	}
}

// TestRuleSetLookup 验证规则版本查询。
func TestRuleSetLookup(t *testing.T) {
	if _, err := GetRuleSet(""); err != nil {
		t.Fatal("空版本应回落到默认版本")
	}
	if _, err := GetRuleSet("v9.9"); err == nil {
		t.Fatal("未知版本应报错")
	}
	if len(RuleVersions()) < 2 {
		t.Fatal("应至少提供两个规则版本")
	}
}

// TestBackoff 验证任务退避策略。
func TestBackoff(t *testing.T) {
	if Backoff(1) != Backoff(1) {
		t.Fatal("退避应稳定")
	}
	if Backoff(3) <= Backoff(1) {
		t.Fatal("退避应随次数增加")
	}
	if Backoff(100) > 30*1e9*2 {
		t.Fatal("退避应有上限")
	}
}

// TestListOptsNormalize 验证分页参数白名单校验。
func TestListOptsNormalize(t *testing.T) {
	o := &ListOpts{Sort: "evil;DROP TABLE", Filters: map[string]string{}}
	if err := o.Normalize(SectionSortable); err == nil {
		t.Fatal("非法排序字段应被拒绝")
	}
	o2 := &ListOpts{Sort: "name", Order: "asc", Filters: map[string]string{"status": "ACTIVE"}}
	if err := o2.Normalize(SectionSortable); err != nil {
		t.Fatal(err)
	}
	if o2.OrderClause(SectionSortable) == "" {
		t.Fatal("应生成排序子句")
	}
}
