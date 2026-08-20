package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bridgemon/internal/domain"
)

// isUniqueErr 判断是否为 SQLite 唯一约束冲突。
func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// GaugeRepo 为应变计仓储。
type GaugeRepo struct{}

// NewGaugeRepo 构造应变计仓储。
func NewGaugeRepo() *GaugeRepo { return &GaugeRepo{} }

// Create 插入应变计。
func (r *GaugeRepo) Create(ctx context.Context, q Querier, g *domain.StrainGauge) error {
	_, err := q.ExecContext(ctx, `INSERT INTO strain_gauges
		(id, section_id, collector_id, code, position, status, initial_zero_done, current_baseline_id, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		g.ID, g.SectionID, g.CollectorID, g.Code, g.Position, g.Status,
		boolToInt(g.InitialZeroDone), g.CurrentBaselineID, g.Version,
		domain.FormatTime(g.CreatedAt), domain.FormatTime(g.UpdatedAt))
	if err != nil {
		if isUniqueErr(err) {
			return domain.Conflict("应变计", g.Code)
		}
		return err
	}
	return nil
}

// GetByID 按主键查询应变计。
func (r *GaugeRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.StrainGauge, error) {
	row := q.QueryRowContext(ctx, `SELECT id, section_id, collector_id, code, position, status,
		initial_zero_done, current_baseline_id, version, created_at, updated_at
		FROM strain_gauges WHERE id = ?`, id)
	return scanGauge(row)
}

// GetByCode 按编码查询应变计。
func (r *GaugeRepo) GetByCode(ctx context.Context, q Querier, code string) (*domain.StrainGauge, error) {
	row := q.QueryRowContext(ctx, `SELECT id, section_id, collector_id, code, position, status,
		initial_zero_done, current_baseline_id, version, created_at, updated_at
		FROM strain_gauges WHERE code = ?`, code)
	return scanGauge(row)
}

// List 分页查询应变计。
func (r *GaugeRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.StrainGauge], error) {
	if err := opts.Normalize(domain.GaugeSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.GaugeSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM strain_gauges`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, section_id, collector_id, code, position, status,
		initial_zero_done, current_baseline_id, version, created_at, updated_at
		FROM strain_gauges`+where+opts.OrderClause(domain.GaugeSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.StrainGauge, 0, limit)
	for rows.Next() {
		g, err := scanGauge(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *g)
	}
	return &domain.Paged[domain.StrainGauge]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// ListBySection 查询断面下全部应变计（按编码稳定排序）。
func (r *GaugeRepo) ListBySection(ctx context.Context, q Querier, sectionID string) ([]domain.StrainGauge, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, section_id, collector_id, code, position, status,
		initial_zero_done, current_baseline_id, version, created_at, updated_at
		FROM strain_gauges WHERE section_id = ? ORDER BY code ASC`, sectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.StrainGauge
	for rows.Next() {
		g, err := scanGauge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

// Update 以乐观锁更新应变计。
func (r *GaugeRepo) Update(ctx context.Context, q Querier, g *domain.StrainGauge) error {
	res, err := q.ExecContext(ctx, `UPDATE strain_gauges SET
		section_id=?, collector_id=?, code=?, position=?, status=?, initial_zero_done=?, current_baseline_id=?,
		version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		g.SectionID, g.CollectorID, g.Code, g.Position, g.Status,
		boolToInt(g.InitialZeroDone), g.CurrentBaselineID,
		domain.FormatTime(g.UpdatedAt), g.ID, g.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "strain_gauges", g.ID); err != nil {
		return err
	}
	g.Version++
	return nil
}

// HasOpenAnomalyGaugeIDs 返回存在未闭环异常的应变计 ID 集合。
func (r *GaugeRepo) HasOpenAnomalyGaugeIDs(ctx context.Context, q Querier) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT gauge_id FROM anomaly_events WHERE status != 'CLOSED'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func scanGauge(row rowScanner) (*domain.StrainGauge, error) {
	var g domain.StrainGauge
	var zero int
	var createdAt, updatedAt string
	err := row.Scan(&g.ID, &g.SectionID, &g.CollectorID, &g.Code, &g.Position, &g.Status,
		&zero, &g.CurrentBaselineID, &g.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("应变计", "")
	}
	if err != nil {
		return nil, err
	}
	g.InitialZeroDone = zero != 0
	if g.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if g.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &g, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
