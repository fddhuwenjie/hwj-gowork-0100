package store

import (
	"context"
	"testing"

	"bridgemon/internal/domain"
)

// newCheck 构造一条指定状态的核查记录，便于直接落库测试批次汇总口径。
func newCheck(id, batch, status string, score float64) *domain.QualityCheck {
	now := domain.NowUTC()
	return &domain.QualityCheck{
		ID: id, BatchID: batch, RuleVersion: "v1",
		TargetType: "window", TargetID: "win_" + id,
		Status: status, Score: score,
		Issues: []domain.QualityIssue{}, Conclusion: "",
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
}

// TestBatchSummaryMutualExclusion 验证批次汇总口径：CONFIRMED 与 ARCHIVED 必须互斥，
// 归档记录不得同时计入已确认数量，几个状态合计不得超过总数。
func TestBatchSummaryMutualExclusion(t *testing.T) {
	db := openTestDB(t)
	repos := NewRepos()
	ctx := context.Background()

	// 同一批次内覆盖各状态，含一条已归档、一条仍处于确认状态的记录。
	checks := []*domain.QualityCheck{
		newCheck("qc_f1", "B1", domain.QualityFlagged, 80),
		newCheck("qc_r1", "B1", domain.QualityReviewing, 70),
		newCheck("qc_c1", "B1", domain.QualityConfirmed, 90),
		newCheck("qc_a1", "B1", domain.QualityArchived, 95),
	}
	for _, c := range checks {
		if err := repos.Quality.Create(ctx, db, c); err != nil {
			t.Fatal(err)
		}
	}
	// 仅含一条归档记录的批次：不得把已归档计入已确认。
	if err := repos.Quality.Create(ctx, db, newCheck("qc_a2", "B2", domain.QualityArchived, 88)); err != nil {
		t.Fatal(err)
	}

	sums, err := repos.Quality.BatchSummaries(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	byBatch := make(map[string]domain.BatchSummary, len(sums))
	for _, s := range sums {
		byBatch[s.BatchID] = s
	}

	b1, ok := byBatch["B1"]
	if !ok {
		t.Fatalf("缺少批次 B1 的汇总")
	}
	// B1: 2 疑点/复核中 + 1 已确认 + 1 已归档 = 4，确认与归档互斥。
	if b1.Total != 4 {
		t.Fatalf("B1 总数应为 4, got %d", b1.Total)
	}
	if b1.Flagged != 2 {
		t.Fatalf("B1 疑点(含复核中)应为 2, got %d", b1.Flagged)
	}
	if b1.Confirmed != 1 {
		t.Fatalf("B1 已确认应为 1（归档记录不得计入），got %d", b1.Confirmed)
	}
	if b1.Archived != 1 {
		t.Fatalf("B1 已归档应为 1, got %d", b1.Archived)
	}
	if got := b1.Flagged + b1.Confirmed + b1.Archived; got > b1.Total {
		t.Fatalf("B1 状态合计 %d 超过总数 %d：确认与归档口径重叠", got, b1.Total)
	}

	b2, ok := byBatch["B2"]
	if !ok {
		t.Fatalf("缺少批次 B2 的汇总")
	}
	if b2.Total != 1 || b2.Confirmed != 0 || b2.Archived != 1 {
		t.Fatalf("B2 仅归档记录应为 total=1 confirmed=0 archived=1, got %+v", b2)
	}
	if b2.Flagged+b2.Confirmed+b2.Archived != b2.Total {
		t.Fatalf("B2 状态合计应等于总数 1, got flagged=%d confirmed=%d archived=%d",
			b2.Flagged, b2.Confirmed, b2.Archived)
	}
}
