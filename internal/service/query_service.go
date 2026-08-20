package service

import (
	"context"
	"time"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// QueryService 提供派生查询与稳定排序结果。
type QueryService struct {
	base *baseService
}

// RiskGauges 查询近 days 天内缺失率超阈值且未复测完成的应变计及其关联监测断面。
// 结果按缺失率降序、应变计编码升序稳定排序。
func (s *QueryService) RiskGauges(ctx context.Context, days int, ruleVersion string) ([]store.RiskGaugeRow, error) {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		return nil, domain.Validation("查询天数不能超过 90")
	}
	rule, err := domain.GetRuleSet(ruleVersion)
	if err != nil {
		return nil, err
	}
	since := domain.FormatTime(domain.NowUTC().Add(-time.Duration(days) * 24 * time.Hour))
	return queryRiskGauges(ctx, s.base.repos, s.base.db, since, rule.MissingRateMax)
}

func queryRiskGauges(ctx context.Context, repos *store.Repos, q store.Querier, since string, threshold float64) ([]store.RiskGaugeRow, error) {
	return repos.Missing.ListRiskGauges(ctx, q, since, threshold)
}

// DriftSegments 返回各采集仪时钟漂移超阈值的数据段数量（稳定排序）。
func (s *QueryService) DriftSegments(ctx context.Context) ([]store.DriftSegmentStat, error) {
	return s.base.repos.Collectors.DriftSegmentCounts(ctx, s.base.db)
}

// BatchSummaries 返回各执行批次核查汇总（稳定排序）。
func (s *QueryService) BatchSummaries(ctx context.Context) ([]domain.BatchSummary, error) {
	return s.base.repos.Quality.BatchSummaries(ctx, s.base.db)
}

// SegmentSummary 返回各区段断面统计（稳定排序）。
func (s *QueryService) SegmentSummary(ctx context.Context) ([]store.SegmentStat, error) {
	return s.base.repos.Sections.CountBySegment(ctx, s.base.db)
}

// RuleVersions 返回可用规则版本列表。
func (s *QueryService) RuleVersions() []domain.RuleSet {
	return domain.RuleVersions()
}
