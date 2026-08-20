package service

import (
	"context"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// OverviewService 提供断面总览派生查询：聚合断面、应变计健康、
// 最近窗口与未决事项数量，供监控大屏与前端展示。
type OverviewService struct {
	base *baseService
}

// SectionOverview 为断面总览视图。
type SectionOverview struct {
	Section          *domain.MonitoringSection `json:"section"`
	Gauges           []store.GaugeHealthRow    `json:"gauges"`
	LatestWindow     *domain.SamplingWindow    `json:"latest_window,omitempty"`
	OpenAnomalies    int64                     `json:"open_anomalies"`
	UnresolvedGaps   int64                     `json:"unresolved_gaps"`
	OpenAnomalyGauge bool                      `json:"has_open_anomaly"`
}

// SectionOverview 查询断面总览。
func (s *OverviewService) SectionOverview(ctx context.Context, sectionID string) (*SectionOverview, error) {
	repos := s.base.repos
	sec, err := repos.Sections.GetByID(ctx, s.base.db, sectionID)
	if err != nil {
		return nil, err
	}
	gaugeRows, err := repos.Overview.GaugeHealthBySection(ctx, s.base.db, sectionID)
	if err != nil {
		return nil, err
	}
	openAnomalies, err := repos.Overview.CountOpenAnomaliesBySection(ctx, s.base.db, sectionID)
	if err != nil {
		return nil, err
	}
	unresolved, err := repos.Overview.CountUnresolvedMissingBySection(ctx, s.base.db, sectionID)
	if err != nil {
		return nil, err
	}
	var latest *domain.SamplingWindow
	recent, err := repos.Windows.ListRecentBySection(ctx, s.base.db, sectionID, 1)
	if err != nil {
		return nil, err
	}
	if len(recent) > 0 {
		latest = &recent[0]
	}
	return &SectionOverview{
		Section: sec, Gauges: gaugeRows, LatestWindow: latest,
		OpenAnomalies: openAnomalies, UnresolvedGaps: unresolved,
		OpenAnomalyGauge: openAnomalies > 0,
	}, nil
}
