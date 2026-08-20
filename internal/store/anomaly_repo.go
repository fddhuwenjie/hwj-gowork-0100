package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// AnomalyRepo 为异常事件仓储。
type AnomalyRepo struct{}

// NewAnomalyRepo 构造异常仓储。
func NewAnomalyRepo() *AnomalyRepo { return &AnomalyRepo{} }

// Create 插入异常事件。
func (r *AnomalyRepo) Create(ctx context.Context, q Querier, a *domain.AnomalyEvent) error {
	_, err := q.ExecContext(ctx, `INSERT INTO anomaly_events
		(id, gauge_id, window_id, type, severity, status, title, detail, closed_by, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.GaugeID, a.WindowID, a.Type, a.Severity, a.Status, a.Title, a.Detail, a.ClosedBy, a.Version,
		domain.FormatTime(a.CreatedAt), domain.FormatTime(a.UpdatedAt))
	return err
}

// GetByID 按主键查询异常。
func (r *AnomalyRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.AnomalyEvent, error) {
	row := q.QueryRowContext(ctx, `SELECT id, gauge_id, window_id, type, severity, status, title, detail, closed_by, version, created_at, updated_at
		FROM anomaly_events WHERE id = ?`, id)
	return scanAnomaly(row)
}

// List 分页查询异常。
func (r *AnomalyRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.AnomalyEvent], error) {
	if err := opts.Normalize(domain.AnomalySortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.AnomalySortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM anomaly_events`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, gauge_id, window_id, type, severity, status, title, detail, closed_by, version, created_at, updated_at
		FROM anomaly_events`+where+opts.OrderClause(domain.AnomalySortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.AnomalyEvent, 0, limit)
	for rows.Next() {
		a, err := scanAnomaly(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *a)
	}
	return &domain.Paged[domain.AnomalyEvent]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// Update 以乐观锁更新异常。
func (r *AnomalyRepo) Update(ctx context.Context, q Querier, a *domain.AnomalyEvent) error {
	res, err := q.ExecContext(ctx, `UPDATE anomaly_events SET
		type=?, severity=?, status=?, title=?, detail=?, closed_by=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		a.Type, a.Severity, a.Status, a.Title, a.Detail, a.ClosedBy,
		domain.FormatTime(a.UpdatedAt), a.ID, a.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "anomaly_events", a.ID); err != nil {
		return err
	}
	a.Version++
	return nil
}

// CountOpenByGauge 统计应变计未闭环异常数量。
// "未闭环"以领域 AnomalyEvent.Open() 为准：仅 CLOSED 视为完结；
// RESOLVED 仅为处置阶段，闭环前仍属未完结异常，故须计入（规则 R4 评估门禁、R5 归档门禁依赖此判定）。
func (r *AnomalyRepo) CountOpenByGauge(ctx context.Context, q Querier, gaugeID string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM anomaly_events WHERE gauge_id = ? AND status != 'CLOSED'`, gaugeID).Scan(&n)
	return n, err
}

// ListOpenByGauge 列出应变计未闭环异常（按创建时间升序稳定排序）。
func (r *AnomalyRepo) ListOpenByGauge(ctx context.Context, q Querier, gaugeID string) ([]domain.AnomalyEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, gauge_id, window_id, type, severity, status, title, detail, closed_by, version, created_at, updated_at
		FROM anomaly_events WHERE gauge_id = ? AND status != 'CLOSED' ORDER BY created_at ASC, id ASC`, gaugeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AnomalyEvent
	for rows.Next() {
		a, err := scanAnomaly(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// ExistsSimilarOpen 判断是否已存在同类型、同窗口且未闭环的异常，避免重复告警。
func (r *AnomalyRepo) ExistsSimilarOpen(ctx context.Context, q Querier, gaugeID, windowID, typ string) (bool, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM anomaly_events
		WHERE gauge_id = ? AND window_id = ? AND type = ? AND status != 'CLOSED'`,
		gaugeID, windowID, typ).Scan(&n)
	return n > 0, err
}

func scanAnomaly(row rowScanner) (*domain.AnomalyEvent, error) {
	var a domain.AnomalyEvent
	var createdAt, updatedAt string
	err := row.Scan(&a.ID, &a.GaugeID, &a.WindowID, &a.Type, &a.Severity, &a.Status,
		&a.Title, &a.Detail, &a.ClosedBy, &a.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("异常事件", "")
	}
	if err != nil {
		return nil, err
	}
	if a.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if a.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &a, nil
}
