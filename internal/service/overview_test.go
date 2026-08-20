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
