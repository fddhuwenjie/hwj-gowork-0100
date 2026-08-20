package jobs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"bridgemon/internal/domain"
	"bridgemon/internal/service"
	"bridgemon/internal/store"
)

// newWorkerEnv 构造任务执行器测试环境。
func newWorkerEnv(t *testing.T) (*Worker, *store.Repos, *store.DB, *service.Services) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repos := store.NewRepos()
	svcs := service.NewServices(db, repos)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := NewWorker(db, repos, svcs, time.Hour, 1, logger)
	return w, repos, db, svcs
}

// TestJobRetryAndDead 验证失败任务退避重试与最终 DEAD。
func TestJobRetryAndDead(t *testing.T) {
	w, repos, db, _ := newWorkerEnv(t)
	ctx := context.Background()
	job, err := w.Enqueue(ctx, domain.JobTypeDriftScan, map[string]any{
		"collector_id": "col_missing", "drift_ms": 10}, 2)
	if err != nil {
		t.Fatal(err)
	}
	// 第一次失败：采集仪不存在 → 重试（PENDING，attempts=1）
	claimed, err := repos.Jobs.ClaimDue(ctx, db, domain.FormatTime(domain.NowUTC().Add(time.Second)))
	if err != nil || claimed == nil {
		t.Fatalf("应能认领任务: %v %v", claimed, err)
	}
	w.execute(ctx, claimed)
	got, _ := repos.Jobs.GetByID(ctx, db, job.ID)
	if got.Status != domain.JobPending || got.Attempts != 1 || got.LastError == "" {
		t.Fatalf("首次失败应回到 PENDING 待重试, got %+v", got)
	}
	// 第二次失败：达到最大次数 → DEAD
	claimed2, err := repos.Jobs.ClaimDue(ctx, db, domain.FormatTime(domain.NowUTC().Add(time.Minute)))
	if err != nil || claimed2 == nil {
		t.Fatal("退避后应可再次认领")
	}
	w.execute(ctx, claimed2)
	got2, _ := repos.Jobs.GetByID(ctx, db, job.ID)
	if got2.Status != domain.JobDead {
		t.Fatalf("超过最大次数应 DEAD, got %+v", got2)
	}
}

// TestJobRetryTimeout 验证超时失败与普通失败共用同一重试上限：
// 达到 MaxAttempts 的超时任务应在当次失败后直接置为 DEAD，而非退避重排多跑一轮。
func TestJobRetryTimeout(t *testing.T) {
	w, repos, db, _ := newWorkerEnv(t)
	ctx := context.Background()
	// 漂移扫描处理器固定返回超时错误，模拟漂移扫描超时场景。
	w.handlers[domain.JobTypeDriftScan] = func(context.Context, json.RawMessage) error {
		return context.DeadlineExceeded
	}
	job, err := w.Enqueue(ctx, domain.JobTypeDriftScan, map[string]any{
		"collector_id": "col_any", "drift_ms": 10}, 2)
	if err != nil {
		t.Fatal(err)
	}
	// 第一次失败（超时）：未达上限 → PENDING 待重试，attempts=1
	claimed, err := repos.Jobs.ClaimDue(ctx, db, domain.FormatTime(domain.NowUTC().Add(time.Second)))
	if err != nil || claimed == nil {
		t.Fatalf("应能认领任务: %v %v", claimed, err)
	}
	w.execute(ctx, claimed)
	got, _ := repos.Jobs.GetByID(ctx, db, job.ID)
	if got.Status != domain.JobPending || got.Attempts != 1 || got.LastError == "" {
		t.Fatalf("首次超时应回到 PENDING 待重试, got %+v", got)
	}
	// 第二次失败（超时）：已达上限 → DEAD，当次失败即结束，不再回到待执行
	claimed2, err := repos.Jobs.ClaimDue(ctx, db, domain.FormatTime(domain.NowUTC().Add(time.Minute)))
	if err != nil || claimed2 == nil {
		t.Fatal("退避后应可再次认领")
	}
	w.execute(ctx, claimed2)
	got2, _ := repos.Jobs.GetByID(ctx, db, job.ID)
	if got2.Status != domain.JobDead || got2.Attempts != 2 {
		t.Fatalf("达到上限的超时任务应于当次失败后 DEAD, got %+v", got2)
	}
}

// TestJobSuccess 验证任务成功路径与审计写入。
func TestJobSuccess(t *testing.T) {
	w, repos, db, svcs := newWorkerEnv(t)
	ctx := context.Background()
	// 准备窗口
	sec, _, err := svcs.Daily.CreateSection(ctx, service.CreateSectionInput{
		SegmentCode: "S", SegmentName: "s", Name: "N"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.Daily.TransitionSection(ctx, sec.ID, domain.SectionActive, sec.Version, "t"); err != nil {
		t.Fatal(err)
	}
	col, _, _ := svcs.Daily.CreateCollector(ctx, service.CreateCollectorInput{Code: "CJ"}, "")
	win, _, err := svcs.Daily.CreateWindow(ctx, service.CreateWindowInput{
		SectionID: sec.ID, CollectorID: col.ID,
		StartAt: time.Now().Add(-time.Hour), EndAt: time.Now(), ExpectedCount: 10}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svcs.Daily.IngestWindow(ctx, win.ID, service.IngestInput{ReceivedCount: 10}, ""); err != nil {
		t.Fatal(err)
	}
	job, err := w.Enqueue(ctx, domain.JobTypeAutoQualityCheck, map[string]any{
		"window_id": win.ID, "batch_id": "BJOB"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repos.Jobs.ClaimDue(ctx, db, domain.FormatTime(domain.NowUTC().Add(time.Second)))
	if err != nil || claimed == nil {
		t.Fatal("应能认领任务")
	}
	w.execute(ctx, claimed)
	got, _ := repos.Jobs.GetByID(ctx, db, job.ID)
	if got.Status != domain.JobSucceeded {
		t.Fatalf("任务应成功, got %+v", got2(got))
	}
	// 核查记录应已生成
	p, err := repos.Quality.List(ctx, db, domain.ListOpts{Filters: map[string]string{"batch_id": "BJOB"}})
	if err != nil || p.Total != 1 {
		t.Fatalf("应生成核查记录, got %v %v", p, err)
	}
	// 任务审计应存在
	ap, err := repos.Audit.List(ctx, db, domain.ListOpts{Filters: map[string]string{"entity_id": job.ID}})
	if err != nil || ap.Total == 0 {
		t.Fatalf("应写入任务审计, got %v %v", ap, err)
	}
}

func got2(j *domain.Job) *domain.Job { return j }

// TestEnqueueValidation 验证任务类型校验。
func TestEnqueueValidation(t *testing.T) {
	w, _, _, _ := newWorkerEnv(t)
	if _, err := w.Enqueue(context.Background(), "UNKNOWN", map[string]any{}, 1); err == nil {
		t.Fatal("未知任务类型应被拒绝")
	}
}

// TestHandlerPayloadValidation 验证载荷边界。
func TestHandlerPayloadValidation(t *testing.T) {
	w, _, _, svcs := newWorkerEnv(t)
	_ = w
	h := autoQualityCheckHandler(svcs)
	if err := h(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Fatal("缺少 window_id 应报错")
	}
	if err := h(context.Background(), json.RawMessage(`bad`)); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
}
