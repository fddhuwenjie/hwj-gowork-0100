package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// WindowRepo 为采样窗口仓储。
type WindowRepo struct{}

// NewWindowRepo 构造窗口仓储。
func NewWindowRepo() *WindowRepo { return &WindowRepo{} }

// Create 插入采样窗口。
func (r *WindowRepo) Create(ctx context.Context, q Querier, w *domain.SamplingWindow) error {
	_, err := q.ExecContext(ctx, `INSERT INTO sampling_windows
		(id, section_id, collector_id, start_at, end_at, expected_count, received_count, missing_rate, drift_ms, env_flag, status, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		w.ID, w.SectionID, w.CollectorID,
		domain.FormatTime(w.StartAt), domain.FormatTime(w.EndAt),
		w.ExpectedCount, w.ReceivedCount, w.MissingRate, w.DriftMs, w.EnvFlag, w.Status, w.Version,
		domain.FormatTime(w.CreatedAt), domain.FormatTime(w.UpdatedAt))
	if err != nil {
		return err
	}
	return nil
}

// GetByID 按主键查询窗口。
func (r *WindowRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.SamplingWindow, error) {
	row := q.QueryRowContext(ctx, `SELECT id, section_id, collector_id, start_at, end_at, expected_count,
		received_count, missing_rate, drift_ms, env_flag, status, version, created_at, updated_at
		FROM sampling_windows WHERE id = ?`, id)
	return scanWindow(row)
}

// List 分页查询窗口。
func (r *WindowRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.SamplingWindow], error) {
	if err := opts.Normalize(domain.WindowSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.WindowSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM sampling_windows`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, section_id, collector_id, start_at, end_at, expected_count,
		received_count, missing_rate, drift_ms, env_flag, status, version, created_at, updated_at
		FROM sampling_windows`+where+opts.OrderClause(domain.WindowSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.SamplingWindow, 0, limit)
	for rows.Next() {
		w, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *w)
	}
	return &domain.Paged[domain.SamplingWindow]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// Update 以乐观锁更新窗口。
func (r *WindowRepo) Update(ctx context.Context, q Querier, w *domain.SamplingWindow) error {
	res, err := q.ExecContext(ctx, `UPDATE sampling_windows SET
		received_count=?, missing_rate=?, drift_ms=?, env_flag=?, status=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		w.ReceivedCount, w.MissingRate, w.DriftMs, w.EnvFlag, w.Status,
		domain.FormatTime(w.UpdatedAt), w.ID, w.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "sampling_windows", w.ID); err != nil {
		return err
	}
	w.Version++
	return nil
}

// ListRecentBySection 查询断面最近窗口（用于规则 R10 复测时序校验）。
func (r *WindowRepo) ListRecentBySection(ctx context.Context, q Querier, sectionID string, limit int) ([]domain.SamplingWindow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, section_id, collector_id, start_at, end_at, expected_count,
		received_count, missing_rate, drift_ms, env_flag, status, version, created_at, updated_at
		FROM sampling_windows WHERE section_id = ? ORDER BY start_at DESC, id DESC LIMIT ?`, sectionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SamplingWindow
	for rows.Next() {
		w, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

// CountDriftExceeded 统计某采集仪漂移超阈值的数据段数量。
func (r *WindowRepo) CountDriftExceeded(ctx context.Context, q Querier, collectorID string, thresholdMs int64) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM sampling_windows
		WHERE collector_id = ? AND ABS(drift_ms) > ?`, collectorID, thresholdMs).Scan(&n)
	return n, err
}

func scanWindow(row rowScanner) (*domain.SamplingWindow, error) {
	var w domain.SamplingWindow
	var startAt, endAt, createdAt, updatedAt string
	err := row.Scan(&w.ID, &w.SectionID, &w.CollectorID, &startAt, &endAt,
		&w.ExpectedCount, &w.ReceivedCount, &w.MissingRate, &w.DriftMs, &w.EnvFlag, &w.Status,
		&w.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("采样窗口", "")
	}
	if err != nil {
		return nil, err
	}
	if w.StartAt, err = domain.ParseTime(startAt); err != nil {
		return nil, err
	}
	if w.EndAt, err = domain.ParseTime(endAt); err != nil {
		return nil, err
	}
	if w.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if w.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &w, nil
}
