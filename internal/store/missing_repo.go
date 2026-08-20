package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// MissingRepo 为缺测区间仓储。
type MissingRepo struct{}

// NewMissingRepo 构造缺测区间仓储。
func NewMissingRepo() *MissingRepo { return &MissingRepo{} }

// Create 插入缺测区间；同一应变计同一窗口唯一。
func (r *MissingRepo) Create(ctx context.Context, q Querier, m *domain.MissingInterval) error {
	_, err := q.ExecContext(ctx, `INSERT INTO missing_intervals
		(id, gauge_id, window_id, start_at, end_at, missing_rate, status, retest_task_id, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.GaugeID, m.WindowID, domain.FormatTime(m.StartAt), domain.FormatTime(m.EndAt),
		m.MissingRate, m.Status, m.RetestTaskID, m.Version,
		domain.FormatTime(m.CreatedAt), domain.FormatTime(m.UpdatedAt))
	if err != nil {
		if isUniqueErr(err) {
			return domain.Conflict("缺测区间", m.GaugeID+"/"+m.WindowID)
		}
		return err
	}
	return nil
}

// GetByID 按主键查询缺测区间。
func (r *MissingRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.MissingInterval, error) {
	row := q.QueryRowContext(ctx, `SELECT id, gauge_id, window_id, start_at, end_at, missing_rate, status, retest_task_id, version, created_at, updated_at
		FROM missing_intervals WHERE id = ?`, id)
	return scanMissing(row)
}

// List 分页查询缺测区间。
func (r *MissingRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.MissingInterval], error) {
	if err := opts.Normalize(domain.MissingSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.MissingSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM missing_intervals`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, gauge_id, window_id, start_at, end_at, missing_rate, status, retest_task_id, version, created_at, updated_at
		FROM missing_intervals`+where+opts.OrderClause(domain.MissingSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.MissingInterval, 0, limit)
	for rows.Next() {
		m, err := scanMissing(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return &domain.Paged[domain.MissingInterval]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// Update 以乐观锁更新缺测区间。
func (r *MissingRepo) Update(ctx context.Context, q Querier, m *domain.MissingInterval) error {
	res, err := q.ExecContext(ctx, `UPDATE missing_intervals SET
		status=?, retest_task_id=?, missing_rate=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		m.Status, m.RetestTaskID, m.MissingRate,
		domain.FormatTime(m.UpdatedAt), m.ID, m.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "missing_intervals", m.ID); err != nil {
		return err
	}
	m.Version++
	return nil
}

// RiskGaugeRow 为“近 N 天缺失率超阈值且未复测”派生查询的行结构。
type RiskGaugeRow struct {
	GaugeID     string  `json:"gauge_id"`
	GaugeCode   string  `json:"gauge_code"`
	GaugeStatus string  `json:"gauge_status"`
	SectionID   string  `json:"section_id"`
	SectionName string  `json:"section_name"`
	SegmentCode string  `json:"segment_code"`
	SegmentName string  `json:"segment_name"`
	IntervalID  string  `json:"interval_id"`
	WindowID    string  `json:"window_id"`
	MissingRate float64 `json:"missing_rate"`
	Status      string  `json:"status"`
	EndAt       string  `json:"end_at"`
}

// ListRiskGauges 查询指定天数内缺失率超阈值且未复测完成的缺测区间，
// 关联应变计与监测断面；按缺失率降序、应变计编码升序稳定排序。
func (r *MissingRepo) ListRiskGauges(ctx context.Context, q Querier, sinceTime string, threshold float64) ([]RiskGaugeRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.gauge_id, g.code, g.status, s.id, s.name, s.segment_code, s.segment_name,
		m.id, m.window_id, m.missing_rate, m.status, m.end_at
		FROM missing_intervals m
		JOIN strain_gauges g ON g.id = m.gauge_id
		JOIN monitoring_sections s ON s.id = g.section_id
		WHERE m.status IN ('OPEN','RETESTING')
		  AND m.missing_rate >= ?
		  AND m.end_at >= ?
		ORDER BY m.missing_rate DESC, g.code ASC, m.id ASC`, threshold, sinceTime)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RiskGaugeRow, 0)
	for rows.Next() {
		var row RiskGaugeRow
		if err := rows.Scan(&row.GaugeID, &row.GaugeCode, &row.GaugeStatus,
			&row.SectionID, &row.SectionName, &row.SegmentCode, &row.SegmentName,
			&row.IntervalID, &row.WindowID, &row.MissingRate, &row.Status, &row.EndAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ListUnresolvedByGauge 查询应变计未复测完成的缺测区间（按结束时间升序）。
func (r *MissingRepo) ListUnresolvedByGauge(ctx context.Context, q Querier, gaugeID string) ([]domain.MissingInterval, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, gauge_id, window_id, start_at, end_at, missing_rate, status, retest_task_id, version, created_at, updated_at
		FROM missing_intervals WHERE gauge_id = ? AND status IN ('OPEN','RETESTING')
		ORDER BY end_at ASC, id ASC`, gaugeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MissingInterval
	for rows.Next() {
		m, err := scanMissing(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func scanMissing(row rowScanner) (*domain.MissingInterval, error) {
	var m domain.MissingInterval
	var startAt, endAt, createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.GaugeID, &m.WindowID, &startAt, &endAt, &m.MissingRate,
		&m.Status, &m.RetestTaskID, &m.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("缺测区间", "")
	}
	if err != nil {
		return nil, err
	}
	if m.StartAt, err = domain.ParseTime(startAt); err != nil {
		return nil, err
	}
	if m.EndAt, err = domain.ParseTime(endAt); err != nil {
		return nil, err
	}
	if m.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}
