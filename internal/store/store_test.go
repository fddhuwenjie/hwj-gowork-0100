package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bridgemon/internal/domain"
)

// openTestDB 在临时目录创建真实 SQLite 文件库。
func openTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func newSection(id string) *domain.MonitoringSection {
	now := domain.NowUTC()
	return &domain.MonitoringSection{
		ID: id, SegmentCode: "SEG-A", SegmentName: "主桥", Name: "S1",
		Status: domain.SectionPlanned, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
}

// TestSectionRepoCRUD 验证断面仓储增查改与乐观锁。
func TestSectionRepoCRUD(t *testing.T) {
	db := openTestDB(t)
	repo := NewSectionRepo()
	ctx := context.Background()

	sec := newSection("sec_t1")
	if err := repo.Create(ctx, db, sec); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetByID(ctx, db, sec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "S1" || got.Status != domain.SectionPlanned {
		t.Fatalf("读出数据不符: %+v", got)
	}

	// 乐观锁：正确版本更新成功
	got.Status = domain.SectionActive
	got.UpdatedAt = domain.NowUTC()
	if err := repo.Update(ctx, db, got); err != nil {
		t.Fatal(err)
	}
	// 旧版本再次更新应冲突
	stale := *got
	stale.Version = 1
	if err := repo.Update(ctx, db, &stale); err == nil {
		t.Fatal("过期版本更新应失败")
	}
	// 不存在 ID 更新应返回不存在
	ghost := newSection("sec_ghost")
	if err := repo.Update(ctx, db, ghost); err == nil {
		t.Fatal("更新不存在实体应失败")
	}
	if _, err := repo.GetByID(ctx, db, "sec_none"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("查询不存在 ID 应返回 NOT_FOUND, got %v", err)
	}
}

// TestPaginationAndSort 验证分页、过滤与稳定排序。
func TestPaginationAndSort(t *testing.T) {
	db := openTestDB(t)
	repo := NewSectionRepo()
	ctx := context.Background()
	names := []string{"C断面", "A断面", "B断面"}
	for i, n := range names {
		s := newSection(domain.NewID("sec"))
		s.Name = n
		s.Status = domain.SectionPlanned
		if i == 0 {
			s.Status = domain.SectionActive
		}
		if err := repo.Create(ctx, db, s); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond) // 保证 created_at 可区分
	}
	// 按名称升序
	p, err := repo.List(ctx, db, domain.ListOpts{Sort: "name", Order: "asc", PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 3 || len(p.Items) != 3 {
		t.Fatalf("总数应为 3, got %d", p.Total)
	}
	if p.Items[0].Name != "A断面" || p.Items[2].Name != "C断面" {
		t.Fatalf("排序错误: %v %v", p.Items[0].Name, p.Items[2].Name)
	}
	// 过滤
	p2, err := repo.List(ctx, db, domain.ListOpts{Filters: map[string]string{"status": "ACTIVE"}})
	if err != nil {
		t.Fatal(err)
	}
	if p2.Total != 1 {
		t.Fatalf("ACTIVE 过滤应为 1 条, got %d", p2.Total)
	}
	// 分页
	p3, err := repo.List(ctx, db, domain.ListOpts{Sort: "name", Order: "asc", Page: 2, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p3.Items) != 1 || p3.Items[0].Name != "C断面" {
		t.Fatalf("第二页应为 C断面, got %+v", p3.Items)
	}
	// 非法排序字段
	if _, err := repo.List(ctx, db, domain.ListOpts{Sort: "1;DROP"}); err == nil {
		t.Fatal("非法排序字段应报错")
	}
}

// TestWithTxRollback 验证事务回滚：多步写入中途失败，全部不落库。
func TestWithTxRollback(t *testing.T) {
	db := openTestDB(t)
	repos := NewRepos()
	ctx := context.Background()

	err := db.WithTx(ctx, func(tx Tx) error {
		if err := repos.Sections.Create(ctx, tx, newSection("sec_rb")); err != nil {
			return err
		}
		return errors.New("模拟中途失败")
	})
	if err == nil {
		t.Fatal("事务应返回错误")
	}
	if _, err := repos.Sections.GetByID(ctx, db, "sec_rb"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("回滚后记录不应存在, got %v", err)
	}
}

// TestReopenRecovery 验证进程关闭后使用同一数据库文件可恢复数据。
func TestReopenRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.db")
	ctx := context.Background()

	db1, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repos := NewRepos()
	sec := newSection("sec_rec")
	if err := repos.Sections.Create(ctx, db1, sec); err != nil {
		t.Fatal(err)
	}
	job := &domain.Job{
		ID: "job_rec", Type: domain.JobTypeDriftScan, Status: domain.JobRunning,
		Attempts: 1, MaxAttempts: 3, NextRunAt: domain.NowUTC(),
		CreatedAt: domain.NowUTC(), UpdatedAt: domain.NowUTC(),
	}
	if err := repos.Jobs.Create(ctx, db1, job); err != nil {
		t.Fatal(err)
	}
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}

	// 模拟进程重启：重新打开同一文件
	db2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	got, err := repos.Sections.GetByID(ctx, db2, "sec_rec")
	if err != nil {
		t.Fatalf("重启后数据应可恢复: %v", err)
	}
	if got.Name != "S1" {
		t.Fatalf("恢复数据不符: %+v", got)
	}
	// 遗留 RUNNING 任务可恢复为 PENDING
	n, err := repos.Jobs.RequeueStale(ctx, db2)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("应恢复 1 个 RUNNING 任务, got %d", n)
	}
	j, err := repos.Jobs.GetByID(ctx, db2, "job_rec")
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != domain.JobPending {
		t.Fatalf("任务应被重置为 PENDING, got %s", j.Status)
	}
}

// TestDerivedQueries 验证派生查询的统计与稳定排序。
func TestDerivedQueries(t *testing.T) {
	db := openTestDB(t)
	repos := NewRepos()
	ctx := context.Background()
	now := domain.NowUTC()

	col := &domain.DataCollector{ID: "col_q", Code: "C1", Status: domain.CollectorActive,
		DriftThresholdMs: 500, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := repos.Collectors.Create(ctx, db, col); err != nil {
		t.Fatal(err)
	}
	sec := newSection("sec_q")
	sec.Status = domain.SectionActive
	if err := repos.Sections.Create(ctx, db, sec); err != nil {
		t.Fatal(err)
	}
	// 三个窗口，两个漂移超限
	for i, drift := range []int64{100, 900, 1200} {
		w := &domain.SamplingWindow{
			ID: domain.NewID("win"), SectionID: sec.ID, CollectorID: col.ID,
			StartAt: now.Add(-time.Duration(i+2) * time.Hour), EndAt: now.Add(-time.Duration(i+1) * time.Hour),
			ExpectedCount: 100, ReceivedCount: 100, DriftMs: drift,
			EnvFlag: domain.EnvFlagNone, Status: domain.WindowComplete, Version: 1,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := repos.Windows.Create(ctx, db, w); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := repos.Collectors.DriftSegmentCounts(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].ExceedCount != 2 {
		t.Fatalf("漂移超限应为 2 段, got %+v", stats)
	}
	n, err := repos.Windows.CountDriftExceeded(ctx, db, col.ID, 500)
	if err != nil || n != 2 {
		t.Fatalf("CountDriftExceeded 应为 2, got %d %v", n, err)
	}
}

// TestCountOpenByGaugeTreatsResolvedAsOpen 验证"未闭环"判定与领域 AnomalyEvent.Open()
// 一致：RESOLVED 只是处置阶段，闭环（CLOSED）前仍属未完结异常。
// 规则 R4/R5 的评估门禁依赖该查询，须把 RESOLVED 计为未闭环。
func TestCountOpenByGaugeTreatsResolvedAsOpen(t *testing.T) {
	db := openTestDB(t)
	repos := NewRepos()
	ctx := context.Background()
	now := domain.NowUTC()

	sec := newSection("sec_o")
	sec.Status = domain.SectionActive
	if err := repos.Sections.Create(ctx, db, sec); err != nil {
		t.Fatal(err)
	}
	g := &domain.StrainGauge{
		ID: "g_open", SectionID: sec.ID, Code: "G-O", Status: domain.GaugeActive,
		InitialZeroDone: true, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := repos.Gauges.Create(ctx, db, g); err != nil {
		t.Fatal(err)
	}
	mkAnomaly := func(id, status string) *domain.AnomalyEvent {
		return &domain.AnomalyEvent{
			ID: id, GaugeID: g.ID, Type: domain.AnomalyManual,
			Severity: "MEDIUM", Status: status, Title: "T", Detail: "D",
			Version: 1, CreatedAt: now, UpdatedAt: now,
		}
	}
	// 仅 RESOLVED（尚未 CLOSED）→ 应计为 1 条未闭环
	if err := repos.Anomalies.Create(ctx, db, mkAnomaly("ano_res", domain.AnomalyResolved)); err != nil {
		t.Fatal(err)
	}
	n, err := repos.Anomalies.CountOpenByGauge(ctx, db, "g_open")
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("RESOLVED 未闭环异常应计为 1 条未闭环, got %d", n)
	}
	// 真正闭环（CLOSED）→ 计为 0
	a, err := repos.Anomalies.GetByID(ctx, db, "ano_res")
	if err != nil {
		t.Fatal(err)
	}
	a.Status = domain.AnomalyClosed
	if err := repos.Anomalies.Update(ctx, db, a); err != nil {
		t.Fatal(err)
	}
	n, err = repos.Anomalies.CountOpenByGauge(ctx, db, "g_open")
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("CLOSED 异常应计为 0 条未闭环, got %d", n)
	}
}

// TestUniqueConstraint 验证唯一约束映射为冲突错误。
func TestUniqueConstraint(t *testing.T) {
	db := openTestDB(t)
	repos := NewRepos()
	ctx := context.Background()
	c1 := &domain.DataCollector{ID: "c1", Code: "DUP", Status: "ACTIVE", DriftThresholdMs: 1,
		Version: 1, CreatedAt: domain.NowUTC(), UpdatedAt: domain.NowUTC()}
	if err := repos.Collectors.Create(ctx, db, c1); err != nil {
		t.Fatal(err)
	}
	c2 := *c1
	c2.ID = "c2"
	if err := repos.Collectors.Create(ctx, db, &c2); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("重复编码应返回冲突, got %v", err)
	}
}
