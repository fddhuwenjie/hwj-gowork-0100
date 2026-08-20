package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// CollectorRepo 为数据采集仪仓储。
type CollectorRepo struct{}

// NewCollectorRepo 构造采集仪仓储。
func NewCollectorRepo() *CollectorRepo { return &CollectorRepo{} }

// Create 插入采集仪。
func (r *CollectorRepo) Create(ctx context.Context, q Querier, c *domain.DataCollector) error {
	_, err := q.ExecContext(ctx, `INSERT INTO data_collectors
		(id, code, model, status, drift_threshold_ms, last_drift_ms, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Code, c.Model, c.Status, c.DriftThresholdMs, c.LastDriftMs, c.Version,
		domain.FormatTime(c.CreatedAt), domain.FormatTime(c.UpdatedAt))
	if err != nil {
		if isUniqueErr(err) {
			return domain.Conflict("数据采集仪", c.Code)
		}
		return err
	}
	return nil
}

// GetByID 按主键查询采集仪。
func (r *CollectorRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.DataCollector, error) {
	row := q.QueryRowContext(ctx, `SELECT id, code, model, status, drift_threshold_ms, last_drift_ms, version, created_at, updated_at
		FROM data_collectors WHERE id = ?`, id)
	return scanCollector(row)
}

// List 分页查询采集仪。
func (r *CollectorRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.DataCollector], error) {
	if err := opts.Normalize(domain.CollectorSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.CollectorSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM data_collectors`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, code, model, status, drift_threshold_ms, last_drift_ms, version, created_at, updated_at
		FROM data_collectors`+where+opts.OrderClause(domain.CollectorSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.DataCollector, 0, limit)
	for rows.Next() {
		c, err := scanCollector(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *c)
	}
	return &domain.Paged[domain.DataCollector]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// Update 以乐观锁更新采集仪。
func (r *CollectorRepo) Update(ctx context.Context, q Querier, c *domain.DataCollector) error {
	res, err := q.ExecContext(ctx, `UPDATE data_collectors SET
		model=?, status=?, drift_threshold_ms=?, last_drift_ms=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		c.Model, c.Status, c.DriftThresholdMs, c.LastDriftMs,
		domain.FormatTime(c.UpdatedAt), c.ID, c.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "data_collectors", c.ID); err != nil {
		return err
	}
	c.Version++
	return nil
}

// DriftSegmentCounts 统计各采集仪时钟漂移超阈值的数据段数量（派生查询）。
// 超限判定按漂移绝对值与阈值比较，与 DriftExceeded/EvaluateWindow/CountDriftExceeded 一致，
// 因此负向漂移超过阈值同样计入；阈值内（含负值）不误报。
// 结果按超限段数降序、采集仪编码升序稳定排序。
func (r *CollectorRepo) DriftSegmentCounts(ctx context.Context, q Querier) ([]DriftSegmentStat, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.code, c.drift_threshold_ms, c.last_drift_ms,
		COUNT(w.id) AS exceed_count
		FROM data_collectors c
		LEFT JOIN sampling_windows w ON w.collector_id = c.id AND ABS(w.drift_ms) > c.drift_threshold_ms
		GROUP BY c.id, c.code, c.drift_threshold_ms, c.last_drift_ms
		ORDER BY exceed_count DESC, c.code ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DriftSegmentStat, 0)
	for rows.Next() {
		var st DriftSegmentStat
		if err := rows.Scan(&st.CollectorID, &st.Code, &st.ThresholdMs, &st.LastDriftMs, &st.ExceedCount); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// DriftSegmentStat 为单台采集仪漂移超限统计。
type DriftSegmentStat struct {
	CollectorID string `json:"collector_id"`
	Code        string `json:"code"`
	ThresholdMs int64  `json:"threshold_ms"`
	LastDriftMs int64  `json:"last_drift_ms"`
	ExceedCount int64  `json:"exceed_count"`
}

func scanCollector(row rowScanner) (*domain.DataCollector, error) {
	var c domain.DataCollector
	var createdAt, updatedAt string
	err := row.Scan(&c.ID, &c.Code, &c.Model, &c.Status, &c.DriftThresholdMs, &c.LastDriftMs,
		&c.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("数据采集仪", "")
	}
	if err != nil {
		return nil, err
	}
	if c.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if c.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &c, nil
}
