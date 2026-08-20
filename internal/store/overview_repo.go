package store

import (
	"context"

	"bridgemon/internal/domain"
)

// OverviewRepo 提供断面总览所需的跨表统计查询。
type OverviewRepo struct {
	gauges   *GaugeRepo
	windows  *WindowRepo
	missing  *MissingRepo
	anomaly  *AnomalyRepo
}

// NewOverviewRepo 构造总览仓储。
func NewOverviewRepo() *OverviewRepo {
	return &OverviewRepo{
		gauges:  NewGaugeRepo(),
		windows: NewWindowRepo(),
		missing: NewMissingRepo(),
		anomaly: NewAnomalyRepo(),
	}
}

// CountUnresolvedMissingBySection 统计断面下未复测完成的缺测区间数量。
func (r *OverviewRepo) CountUnresolvedMissingBySection(ctx context.Context, q Querier, sectionID string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM missing_intervals m
		JOIN strain_gauges g ON g.id = m.gauge_id
		WHERE g.section_id = ? AND m.status IN ('OPEN','RETESTING')`, sectionID).Scan(&n)
	return n, err
}

// CountOpenAnomaliesBySection 统计断面下未闭环异常数量。
func (r *OverviewRepo) CountOpenAnomaliesBySection(ctx context.Context, q Querier, sectionID string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM anomaly_events a
		JOIN strain_gauges g ON g.id = a.gauge_id
		WHERE g.section_id = ? AND a.status != 'CLOSED'`, sectionID).Scan(&n)
	return n, err
}

// GaugeHealthRow 为断面总览中单个应变计的健康行。
type GaugeHealthRow struct {
	Gauge           domain.StrainGauge `json:"gauge"`
	OpenAnomalies   int64              `json:"open_anomalies"`
	UnresolvedGaps  int64              `json:"unresolved_gaps"`
	CurrentBaseline string             `json:"current_baseline_id"`
}

// GaugeHealthBySection 统计断面下各应变计的未闭环异常与未复测缺测数量（按编码稳定排序）。
func (r *OverviewRepo) GaugeHealthBySection(ctx context.Context, q Querier, sectionID string) ([]GaugeHealthRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT g.id,
		(SELECT COUNT(1) FROM anomaly_events a WHERE a.gauge_id = g.id AND a.status != 'CLOSED') AS open_anomalies,
		(SELECT COUNT(1) FROM missing_intervals m WHERE m.gauge_id = g.id AND m.status IN ('OPEN','RETESTING')) AS unresolved_gaps
		FROM strain_gauges g WHERE g.section_id = ? ORDER BY g.code ASC`, sectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string][2]int64{}
	for rows.Next() {
		var id string
		var a, m int64
		if err := rows.Scan(&id, &a, &m); err != nil {
			return nil, err
		}
		counts[id] = [2]int64{a, m}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	gauges, err := r.gauges.ListBySection(ctx, q, sectionID)
	if err != nil {
		return nil, err
	}
	out := make([]GaugeHealthRow, 0, len(gauges))
	for _, g := range gauges {
		c := counts[g.ID]
		out = append(out, GaugeHealthRow{
			Gauge: g, OpenAnomalies: c[0], UnresolvedGaps: c[1], CurrentBaseline: g.CurrentBaselineID,
		})
	}
	return out, nil
}
