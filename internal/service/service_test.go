package service

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// newTestEnv 构造基于真实 SQLite 文件的测试环境。
func newTestEnv(t *testing.T) (*Services, *store.Repos, *store.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repos := store.NewRepos()
	return NewServices(db, repos), repos, db
}

// setupActiveGauge 准备一个在测应变计及其上下游实体。
func setupActiveGauge(t *testing.T, svcs *Services) (sectionID, collectorID, gaugeID string) {
	t.Helper()
	ctx := context.Background()
	sec, _, err := svcs.Daily.CreateSection(ctx, CreateSectionInput{
		SegmentCode: "SEG-T", SegmentName: "试验桥", Name: "T1断面"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Daily.TransitionSection(ctx, sec.ID, domain.SectionActive, sec.Version, "tester"); err != nil {
		t.Fatal(err)
	}
	col, _, err := svcs.Daily.CreateCollector(ctx, CreateCollectorInput{Code: "COL-T", DriftThresholdMs: 500}, "")
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := svcs.Daily.InstallGauge(ctx, InstallGaugeInput{
		SectionID: sec.ID, CollectorID: col.ID, Code: "G-T-1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	// R1: 未标定禁止激活
	if _, err := svcs.Daily.TransitionGauge(ctx, g.ID, domain.GaugeActive, g.Version, "tester"); !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("未标定激活应触发规则违反, got %v", err)
	}
	if _, err := svcs.Daily.AddBaseline(ctx, g.ID, AddBaselineInput{
		Kind: domain.BaselineInitialZero, ZeroValue: 1000, Coeff: 1.0, Operator: "张工"}); err != nil {
		t.Fatal(err)
	}
	g2, err := svcs.Daily.TransitionGauge(ctx, g.ID, domain.GaugeActive, g.Version+1, "tester")
	if err != nil {
		t.Fatal(err)
	}
	return sec.ID, col.ID, g2.ID
}

// TestDailyFlowFull 验证日常作业主流程：布设→安装→标定→在测→窗口→回传。
func TestDailyFlowFull(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)

	// R9: 断面未 ACTIVE 时禁止建窗（先验证规则，使用新断面）
	sec2, _, _ := svcs.Daily.CreateSection(ctx, CreateSectionInput{
		SegmentCode: "SEG-T", SegmentName: "试验桥", Name: "T2断面"}, "")
	_, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: sec2.ID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 100}, "")
	if !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("R9 应阻止非 ACTIVE 断面建窗, got %v", err)
	}

	w, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 1000}, "")
	if err != nil {
		t.Fatal(err)
	}
	// 回传 90% 数据 → 缺失率 10% > 2% 阈值 → 级联生成缺测区间/复测任务/异常
	got, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 900}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.WindowIncomplete || got.MissingRate != 0.1 {
		t.Fatalf("窗口应为 INCOMPLETE 且缺失率 0.1, got %+v", got)
	}
	p, err := svcs.Query.RiskGauges(ctx, 7, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 1 || p[0].GaugeCode != "G-T-1" {
		t.Fatalf("风险查询应返回 1 条, got %+v", p)
	}
}

// TestIngestIdempotent 验证回传幂等：相同幂等键重复提交只生效一次。
func TestIngestIdempotent(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 100}, "")
	_, replay1, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 80}, "idem-ing-1")
	if err != nil || replay1 {
		t.Fatalf("首次执行不应为重放, replay=%v err=%v", replay1, err)
	}
	_, replay2, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 80}, "idem-ing-1")
	if err != nil || !replay2 {
		t.Fatalf("重复提交应命中幂等重放, replay=%v err=%v", replay2, err)
	}
	// 缺测区间只应生成一次
	p, err := repos.Missing.List(ctx, db, domain.ListOpts{Filters: map[string]string{"window_id": w.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 1 {
		t.Fatalf("缺测区间应只生成一次, got %d", p.Total)
	}
}

// TestEnvOutOfRange 验证规则 R3：环境超范围数据被标记并产生异常。
func TestEnvOutOfRange(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	secID, colID, gagID := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 100}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 100}, ""); err != nil {
		t.Fatal(err)
	}
	rec, err := svcs.Daily.AttachEnv(ctx, w.ID, AttachEnvInput{Temperature: 80, Humidity: 50, WindSpeed: 10})
	if err != nil {
		t.Fatal(err)
	}
	if rec.InRange {
		t.Fatal("温度 80℃ 应判定超范围")
	}
	open, err := svcs.Anomaly.OpenCountByGauge(ctx, gagID)
	if err != nil || open == 0 {
		t.Fatalf("应生成环境异常, got %d %v", open, err)
	}
}

// TestRule4BlocksEvaluation 验证规则 R4：未闭环异常应变计禁止纳入评估。
func TestRule4BlocksEvaluation(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	secID, colID, gagID := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 100}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 50}, ""); err != nil {
		t.Fatal(err)
	}
	// 回传后存在未闭环缺失异常 → 评估被拒绝
	_, _, err := svcs.Quality.RunCheck(ctx, RunCheckInput{
		BatchID: "B1", TargetType: "gauge", TargetID: gagID}, "")
	if !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("R4 应阻止评估, got %v", err)
	}
}

// TestReviewArchiveFlow 验证复核归档流程：核查→复核→确认→闭环异常→归档。
func TestReviewArchiveFlow(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	secID, colID, gagID := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 1000}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 900}, ""); err != nil {
		t.Fatal(err)
	}
	// 窗口核查 → 应 FLAGGED 并生成复核任务
	check, _, err := svcs.Quality.RunCheck(ctx, RunCheckInput{
		BatchID: "B2", TargetType: "window", TargetID: w.ID}, "")
	if err != nil {
		t.Fatal(err)
	}
	if check.Status != domain.QualityReviewing {
		t.Fatalf("有疑点应进入 REVIEWING, got %s", check.Status)
	}
	// 复核任务未完结时提交结论应失败（R5）
	if _, err := svcs.Quality.SubmitReview(ctx, check.ID, SubmitReviewInput{
		Approved: true, Conclusion: "ok", Reviewer: "李工"}); !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("复核任务未完结应拒绝提交, got %v", err)
	}
	// 完结复核任务
	tasks, err := repos.Tasks.ListByRef(ctx, db, "quality_check", check.ID)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("应生成 1 个复核任务, got %v %v", tasks, err)
	}
	rt := tasks[0]
	if _, err := svcs.Task.AssignTask(ctx, rt.ID, "李工", rt.Version, "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Task.StartTask(ctx, rt.ID, rt.Version+1, "李工"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Task.CompleteTask(ctx, rt.ID, rt.Version+2, "李工", "已复核"); err != nil {
		t.Fatal(err)
	}
	confirmed, err := svcs.Quality.SubmitReview(ctx, check.ID, SubmitReviewInput{
		Approved: true, Conclusion: "缺失已确认，同意通过", Reviewer: "李工"})
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != domain.QualityConfirmed {
		t.Fatalf("应为 CONFIRMED, got %s", confirmed.Status)
	}
	// 存在未闭环异常 → 归档被拒（R5）
	if _, err := svcs.Quality.Archive(ctx, check.ID, confirmed.Version, "李工"); !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("未闭环异常应阻止归档, got %v", err)
	}
	// 闭环全部异常
	opens, err := repos.Anomalies.ListOpenByGauge(ctx, db, gagID)
	if err != nil || len(opens) == 0 {
		t.Fatalf("应存在未闭环异常, got %v", err)
	}
	for _, a := range opens {
		v := a.Version
		for _, next := range []string{domain.AnomalyAcknowledged, domain.AnomalyProcessing, domain.AnomalyResolved, domain.AnomalyClosed} {
			cur, err := svcs.Anomaly.TransitionAnomaly(ctx, a.ID, next, v, "李工")
			if err != nil {
				t.Fatal(err)
			}
			v = cur.Version
		}
	}
	archived, err := svcs.Quality.Archive(ctx, check.ID, confirmed.Version, "李工")
	if err != nil {
		t.Fatal(err)
	}
	if archived.Status != domain.QualityArchived {
		t.Fatalf("应为 ARCHIVED, got %s", archived.Status)
	}
}

// TestRetestResolvesMissing 验证复测任务完成联动关闭缺测区间（R7/R10）及回滚。
func TestRetestResolvesMissing(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	base := time.Now().Add(-2 * time.Hour)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: base, EndAt: base.Add(time.Hour), ExpectedCount: 1000}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 800}, ""); err != nil {
		t.Fatal(err)
	}
	p, err := repos.Missing.List(ctx, db, domain.ListOpts{Filters: map[string]string{"window_id": w.ID}})
	if err != nil || p.Total != 1 {
		t.Fatalf("应生成缺测区间, got %v", err)
	}
	interval := p.Items[0]
	// 先派单并开始任务
	task0, err := repos.Tasks.GetByID(ctx, db, interval.RetestTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Task.AssignTask(ctx, task0.ID, "李工", task0.Version, "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Task.StartTask(ctx, task0.ID, task0.Version+1, "李工"); err != nil {
		t.Fatal(err)
	}
	// 无复测窗口时完成复测任务 → R10 违反 → 整体回滚，任务保持 IN_PROGRESS
	if _, err := svcs.Task.CompleteTask(ctx, interval.RetestTaskID, task0.Version+2, "李工", ""); !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("缺少复测窗口应触发 R10, got %v", err)
	}
	task, err := repos.Tasks.GetByID(ctx, db, interval.RetestTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.TaskInProgress {
		t.Fatalf("回滚后任务应保持 IN_PROGRESS, got %s", task.Status)
	}
	// 创建时序合法的复测窗口（开始晚于原窗口结束）
	rw, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID, IsRetest: true,
		StartAt: base.Add(2 * time.Hour), EndAt: base.Add(3 * time.Hour), ExpectedCount: 1000}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svcs.Daily.IngestWindow(ctx, rw.ID, IngestInput{ReceivedCount: 1000}, ""); err != nil {
		t.Fatal(err)
	}
	// 完成复测任务 → 缺测区间联动关闭
	if _, err := svcs.Task.CompleteTask(ctx, interval.RetestTaskID, task.Version, "李工", "复测完成"); err != nil {
		t.Fatal(err)
	}
	final, err := repos.Missing.GetByID(ctx, db, interval.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != domain.MissingResolved {
		t.Fatalf("缺测区间应关闭, got %s", final.Status)
	}
}

// TestRetestWindowBoundaryRejected 验证规则 R10 的严格时序：
// 复测窗口起点 == 原窗口终点（边界相等）时，创建即被拒绝，禁止按合法复测建窗。
// 使用零亚秒分量的固定 UTC 时间，避免存储层毫秒截断造成两侧不等。
func TestRetestWindowBoundaryRejected(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	// 原采样窗口：[base, base+1h]
	if _, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: base, EndAt: base.Add(time.Hour), ExpectedCount: 1000}, ""); err != nil {
		t.Fatal(err)
	}
	// 复测窗口起点 == 原窗口终点：边界相等，R10 必须拒绝（不得视为合法复测）
	_, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID, IsRetest: true,
		StartAt: base.Add(time.Hour), EndAt: base.Add(2 * time.Hour), ExpectedCount: 1000}, "")
	if !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("边界相等的复测窗口应触发 R10, got %v", err)
	}
	// 起点严格晚于原窗口终点：应合法建窗
	if _, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID, IsRetest: true,
		StartAt: base.Add(time.Hour + time.Second), EndAt: base.Add(2 * time.Hour), ExpectedCount: 1000}, ""); err != nil {
		t.Fatalf("严格晚于的复测窗口应建窗成功, got %v", err)
	}
}

// TestRetestClosureBoundaryRejected 验证规则 R10 在闭环环节的严格时序：
// 即便存在起点恰好等于原窗口终点的窗口，复测任务完成也必须触发 R10 并整体回滚，
// 缺测区间保持开启，任务保持 IN_PROGRESS。
func TestRetestClosureBoundaryRejected(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	// 原采样窗口：[base, base+1h]，回传缺失 → 生成缺测区间 m（m.EndAt == base+1h）
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: base, EndAt: base.Add(time.Hour), ExpectedCount: 1000}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 800}, ""); err != nil {
		t.Fatal(err)
	}
	p, err := repos.Missing.List(ctx, db, domain.ListOpts{Filters: map[string]string{"window_id": w.ID}})
	if err != nil || p.Total != 1 {
		t.Fatalf("应生成缺测区间, got %v %v", p, err)
	}
	interval := p.Items[0]
	// 起点恰好等于原窗口终点的窗口（非复测建窗以绕过创建期 R10 校验，模拟历史遗留边界窗口）
	if _, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: base.Add(time.Hour), EndAt: base.Add(2 * time.Hour), ExpectedCount: 1000}, ""); err != nil {
		t.Fatal(err)
	}
	// 派单并开始复测任务
	task0, err := repos.Tasks.GetByID(ctx, db, interval.RetestTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Task.AssignTask(ctx, task0.ID, "李工", task0.Version, "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Task.StartTask(ctx, task0.ID, task0.Version+1, "李工"); err != nil {
		t.Fatal(err)
	}
	// 完成复测任务：仅存在边界相等窗口 → R10 违反 → 整体回滚
	_, err = svcs.Task.CompleteTask(ctx, interval.RetestTaskID, task0.Version+2, "李工", "")
	if !errors.Is(err, domain.ErrRuleViolation) {
		t.Fatalf("边界相等窗口不应视为合法复测，应触发 R10, got %v", err)
	}
	// 回滚后任务保持 IN_PROGRESS
	task, err := repos.Tasks.GetByID(ctx, db, interval.RetestTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.TaskInProgress {
		t.Fatalf("回滚后任务应保持 IN_PROGRESS, got %s", task.Status)
	}
	// 缺测区间未被关闭
	final, err := repos.Missing.GetByID(ctx, db, interval.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != domain.MissingRetesting {
		t.Fatalf("缺测区间应保持开启, got %s", final.Status)
	}
}

// TestBatchPartialFailure 验证批量操作部分失败语义。
func TestBatchPartialFailure(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 100}, "")
	results := svcs.Daily.BatchIngest(ctx, map[string]IngestInput{
		w.ID:          {ReceivedCount: 100},
		"win_notfound": {ReceivedCount: 10},
	})
	var ok, failed int
	for _, r := range results {
		if r.OK {
			ok++
		} else {
			failed++
		}
	}
	if ok != 1 || failed != 1 {
		t.Fatalf("应 1 成功 1 失败, got ok=%d failed=%d (%+v)", ok, failed, results)
	}
}

// TestDriftReportCascade 验证漂移上报级联生成异常与维护任务（UC4）。
func TestDriftReportCascade(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	_, colID, gagID := setupActiveGauge(t, svcs)
	if _, err := svcs.Daily.ReportDrift(ctx, colID, ReportDriftInput{DriftMs: 2000}); err != nil {
		t.Fatal(err)
	}
	open, err := svcs.Anomaly.OpenCountByGauge(ctx, gagID)
	if err != nil || open != 1 {
		t.Fatalf("应生成 1 条漂移异常, got %d %v", open, err)
	}
	// 重复上报不重复生成
	if _, err := svcs.Daily.ReportDrift(ctx, colID, ReportDriftInput{DriftMs: 3000}); err != nil {
		t.Fatal(err)
	}
	open2, _ := svcs.Anomaly.OpenCountByGauge(ctx, gagID)
	if open2 != 1 {
		t.Fatalf("重复上报应去重, got %d", open2)
	}
}

// TestVersionConflict 验证版本冲突处理。
func TestVersionConflict(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	sec, _, _ := svcs.Daily.CreateSection(ctx, CreateSectionInput{
		SegmentCode: "S", SegmentName: "s", Name: "N"}, "")
	if _, err := svcs.Daily.TransitionSection(ctx, sec.ID, domain.SectionActive, sec.Version+99, "t"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("版本不匹配应返回冲突, got %v", err)
	}
}

// TestConcurrentIngest 验证并发回传/读取无数据竞争（配合 -race）。
func TestConcurrentIngest(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	var ids []string
	for i := 0; i < 4; i++ {
		w, _, err := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
			SectionID: secID, CollectorID: colID,
			StartAt: time.Now().Add(time.Duration(i) * time.Hour),
			EndAt:   time.Now().Add(time.Duration(i)*time.Hour + 30*time.Minute),
			ExpectedCount: 100}, "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(idx int, wid string) {
			defer wg.Done()
			if _, _, err := svcs.Daily.IngestWindow(ctx, wid, IngestInput{ReceivedCount: int64(90 + idx)}, ""); err != nil {
				t.Errorf("并发回传失败: %v", err)
			}
			if _, err := repos.Windows.List(ctx, db, domain.ListOpts{}); err != nil {
				t.Errorf("并发读取失败: %v", err)
			}
		}(i, id)
	}
	wg.Wait()
	p, err := repos.Windows.List(ctx, db, domain.ListOpts{})
	if err != nil || p.Total != 4 {
		t.Fatalf("应有 4 个窗口, got %v %v", p, err)
	}
}
