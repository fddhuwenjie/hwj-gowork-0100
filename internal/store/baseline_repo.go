package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// BaselineRepo 为零点基线仓储。
type BaselineRepo struct{}

// NewBaselineRepo 构造基线仓储。
func NewBaselineRepo() *BaselineRepo { return &BaselineRepo{} }

// Create 插入基线版本；同一应变计版本号唯一（规则 R8）。
func (r *BaselineRepo) Create(ctx context.Context, q Querier, b *domain.Baseline) error {
	_, err := q.ExecContext(ctx, `INSERT INTO baselines
		(id, gauge_id, version_no, kind, zero_value, coeff, operator, note, created_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		b.ID, b.GaugeID, b.VersionNo, b.Kind, b.ZeroValue, b.Coeff, b.Operator, b.Note,
		domain.FormatTime(b.CreatedAt))
	if err != nil {
		if isUniqueErr(err) {
			return domain.Conflict("基线版本", b.GaugeID)
		}
		return err
	}
	return nil
}

// GetByID 按主键查询基线。
func (r *BaselineRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.Baseline, error) {
	row := q.QueryRowContext(ctx, `SELECT id, gauge_id, version_no, kind, zero_value, coeff, operator, note, created_at
		FROM baselines WHERE id = ?`, id)
	return scanBaseline(row)
}

// NextVersionNo 返回应变计下一个基线版本号。
func (r *BaselineRepo) NextVersionNo(ctx context.Context, q Querier, gaugeID string) (int64, error) {
	var v sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT MAX(version_no) FROM baselines WHERE gauge_id = ?`, gaugeID).Scan(&v); err != nil {
		return 0, err
	}
	if !v.Valid {
		return 1, nil
	}
	return v.Int64 + 1, nil
}

// HasInitialZero 判断应变计是否已完成初始零点标定。
func (r *BaselineRepo) HasInitialZero(ctx context.Context, q Querier, gaugeID string) (bool, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM baselines WHERE gauge_id = ? AND kind = ?`,
		gaugeID, domain.BaselineInitialZero).Scan(&n)
	return n > 0, err
}

// ListByGauge 查询应变计全部基线版本（版本号升序稳定排序）。
func (r *BaselineRepo) ListByGauge(ctx context.Context, q Querier, gaugeID string) ([]domain.Baseline, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, gauge_id, version_no, kind, zero_value, coeff, operator, note, created_at
		FROM baselines WHERE gauge_id = ? ORDER BY version_no ASC`, gaugeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Baseline
	for rows.Next() {
		b, err := scanBaseline(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// List 分页查询基线。
func (r *BaselineRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.Baseline], error) {
	if err := opts.Normalize(domain.BaselineSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.BaselineSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM baselines`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, gauge_id, version_no, kind, zero_value, coeff, operator, note, created_at
		FROM baselines`+where+opts.OrderClause(domain.BaselineSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.Baseline, 0, limit)
	for rows.Next() {
		b, err := scanBaseline(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *b)
	}
	return &domain.Paged[domain.Baseline]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

func scanBaseline(row rowScanner) (*domain.Baseline, error) {
	var b domain.Baseline
	var createdAt string
	err := row.Scan(&b.ID, &b.GaugeID, &b.VersionNo, &b.Kind, &b.ZeroValue, &b.Coeff, &b.Operator, &b.Note, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("基线", "")
	}
	if err != nil {
		return nil, err
	}
	if b.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	return &b, nil
}
