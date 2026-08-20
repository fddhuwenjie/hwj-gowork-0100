package service

import (
	"context"
	"testing"
	"time"

	"bridgemon/internal/domain"
)

// TestSectionOverview 验证断面总览派生查询。
func TestSectionOverview(t *testing.T) {
	svcs, _, _ := newTestEnv(t)
	ctx := context.Background()
	secID, colID, _ := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 1000}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 900}, ""); err != nil {
		t.Fatal(err)
	}
	ov, err := svcs.Overview.SectionOverview(ctx, secID)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Section.ID != secID || len(ov.Gauges) != 1 {
		t.Fatalf("总览数据不符: %+v", ov)
	}
	if ov.OpenAnomalies == 0 || ov.UnresolvedGaps == 0 {
		t.Fatalf("应统计到未闭环异常与未复测缺测: %+v", ov)
	}
	if ov.LatestWindow == nil || ov.LatestWindow.ID != w.ID {
		t.Fatalf("最近窗口应为回传窗口: %+v", ov.LatestWindow)
	}
	if ov.Gauges[0].UnresolvedGaps != 1 {
		t.Fatalf("应变计缺测数应为 1, got %d", ov.Gauges[0].UnresolvedGaps)
	}
}

// TestRetireGaugeCancelsTasks 验证应变计退役级联取消未完结任务。
func TestRetireGaugeCancelsTasks(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	secID, colID, gagID := setupActiveGauge(t, svcs)
	w, _, _ := svcs.Daily.CreateWindow(ctx, CreateWindowInput{
		SectionID: secID, CollectorID: colID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 1000}, "")
	if _, _, err := svcs.Daily.IngestWindow(ctx, w.ID, IngestInput{ReceivedCount: 800}, ""); err != nil {
		t.Fatal(err)
	}
	// 此时存在复测任务（OPEN）。退役应级联取消。
	p, err := repos.Tasks.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": "OPEN"}})
	if err != nil || p.Total == 0 {
		t.Fatalf("退役前应存在 OPEN 任务, got %v", err)
	}
	g, err := repos.Gauges.GetByID(ctx, db, gagID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Daily.TransitionGauge(ctx, gagID, domain.GaugeSuspended, g.Version, "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Daily.TransitionGauge(ctx, gagID, domain.GaugeRetired, g.Version+1, "lead"); err != nil {
		t.Fatal(err)
	}
	p2, err := repos.Tasks.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": "OPEN"}})
	if err != nil {
		t.Fatal(err)
	}
	if p2.Total != 0 {
		t.Fatalf("退役后不应存在 OPEN 任务, got %d", p2.Total)
	}
	cancelled, err := repos.Tasks.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": "CANCELLED"}})
	if err != nil || cancelled.Total == 0 {
		t.Fatalf("应存在被取消任务, got %v", err)
	}
}

// TestRetireGaugeCancelsAssignedTask 验证退役级联取消已派单（ASSIGNED）维护任务。
// 回归用例：应变计报废前已派单的维护任务在退役后不再滞留 ASSIGNED，班组不再要求处理已不存在的测点。
func TestRetireGaugeCancelsAssignedTask(t *testing.T) {
	svcs, repos, db := newTestEnv(t)
	ctx := context.Background()
	_, colID, gagID := setupActiveGauge(t, svcs)

	// 采集仪漂移上报 → 为该应变计生成时钟漂移异常 + 维护任务（OPEN）。
	if _, err := svcs.Daily.ReportDrift(ctx, colID, ReportDriftInput{DriftMs: 2000}); err != nil {
		t.Fatal(err)
	}
	anomalies, err := repos.Anomalies.ListOpenByGauge(ctx, db, gagID)
	if err != nil || len(anomalies) != 1 {
		t.Fatalf("应生成 1 条漂移异常, got %v %v", anomalies, err)
	}
	tasks, err := repos.Tasks.ListByRef(ctx, db, "anomaly", anomalies[0].ID)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("应生成 1 个维护任务, got %v %v", tasks, err)
	}
	maint := tasks[0]
	if maint.Type != domain.TaskMaintenance || maint.Status != domain.TaskOpen {
		t.Fatalf("维护任务应为 OPEN, got type=%s status=%s", maint.Type, maint.Status)
	}
	// 报废前已派单给工程师 → 进入 ASSIGNED。
	assigned, err := svcs.Task.AssignTask(ctx, maint.ID, "李工", maint.Version, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if assigned.Status != domain.TaskAssigned || assigned.Assignee != "李工" {
		t.Fatalf("派单后应为 ASSIGNED, got %+v", assigned)
	}

	// 退役前确认存在 ASSIGNED 任务（重现报告中的滞留分支）。
	before, err := repos.Tasks.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": "ASSIGNED"}})
	if err != nil || before.Total != 1 {
		t.Fatalf("退役前应存在 1 条 ASSIGNED 任务, got %v %v", before, err)
	}
	g, err := repos.Gauges.GetByID(ctx, db, gagID)
	if err != nil {
		t.Fatal(err)
	}
	// 退役应在同一事务内级联取消该 ASSIGNED 维护任务。
	if _, err := svcs.Daily.TransitionGauge(ctx, gagID, domain.GaugeRetired, g.Version, "lead"); err != nil {
		t.Fatal(err)
	}

	// 退役后 ASSIGNED 应归零（不再滞留已派单状态）。
	afterAssigned, err := repos.Tasks.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": "ASSIGNED"}})
	if err != nil {
		t.Fatal(err)
	}
	if afterAssigned.Total != 0 {
		t.Fatalf("退役后不应残留 ASSIGNED 任务, got %d", afterAssigned.Total)
	}
	// 未完结任务应一并取消：无 OPEN/ASSIGNED/IN_PROGRESS 残留，班组不再处理已不存在的测点。
	for _, st := range []string{domain.TaskOpen, domain.TaskAssigned, domain.TaskInProgress} {
		p, err := repos.Tasks.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": st}})
		if err != nil {
			t.Fatal(err)
		}
		if p.Total != 0 {
			t.Fatalf("退役后不应残留 %s 任务, got %d", st, p.Total)
		}
	}
	// 该维护任务应已流转为 CANCELLED。
	cancelled, err := repos.Tasks.GetByID(ctx, db, maint.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != domain.TaskCancelled {
		t.Fatalf("已派单维护任务应被取消, got %s", cancelled.Status)
	}
}
