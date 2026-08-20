package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"bridgemon/internal/domain"
)

// QualityRepo 为质量核查记录仓储。
type QualityRepo struct{}

// NewQualityRepo 构造核查仓储。
func NewQualityRepo() *QualityRepo { return &QualityRepo{} }

// Create 插入核查记录。
func (r *QualityRepo) Create(ctx context.Context, q Querier, c *domain.QualityCheck) error {
	issues, err := json.Marshal(c.Issues)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO quality_checks
		(id, batch_id, rule_version, target_type, target_id, status, score, issues, conclusion, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.BatchID, c.RuleVersion, c.TargetType, c.TargetID, c.Status, c.Score,
		string(issues), c.Conclusion, c.Version,
		domain.FormatTime(c.CreatedAt), domain.FormatTime(c.UpdatedAt))
	return err
}

// GetByID 按主键查询核查记录。
func (r *QualityRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.QualityCheck, error) {
	row := q.QueryRowContext(ctx, `SELECT id, batch_id, rule_version, target_type, target_id, status, score, issues, conclusion, version, created_at, updated_at
		FROM quality_checks WHERE id = ?`, id)
	return scanQuality(row)
}

// List 分页查询核查记录。
func (r *QualityRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.QualityCheck], error) {
	if err := opts.Normalize(domain.QualitySortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.QualitySortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM quality_checks`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, batch_id, rule_version, target_type, target_id, status, score, issues, conclusion, version, created_at, updated_at
		FROM quality_checks`+where+opts.OrderClause(domain.QualitySortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.QualityCheck, 0, limit)
	for rows.Next() {
		c, err := scanQuality(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *c)
	}
	return &domain.Paged[domain.QualityCheck]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// Update 以乐观锁更新核查记录。
func (r *QualityRepo) Update(ctx context.Context, q Querier, c *domain.QualityCheck) error {
	issues, err := json.Marshal(c.Issues)
	if err != nil {
		return err
	}
	res, err := q.ExecContext(ctx, `UPDATE quality_checks SET
		status=?, score=?, issues=?, conclusion=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		c.Status, c.Score, string(issues), c.Conclusion,
		domain.FormatTime(c.UpdatedAt), c.ID, c.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "quality_checks", c.ID); err != nil {
		return err
	}
	c.Version++
	return nil
}

// ListByTarget 查询对象关联的核查记录（按创建时间升序）。
func (r *QualityRepo) ListByTarget(ctx context.Context, q Querier, targetType, targetID string) ([]domain.QualityCheck, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, batch_id, rule_version, target_type, target_id, status, score, issues, conclusion, version, created_at, updated_at
		FROM quality_checks WHERE target_type = ? AND target_id = ? ORDER BY created_at ASC, id ASC`,
		targetType, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.QualityCheck
	for rows.Next() {
		c, err := scanQuality(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// BatchSummaries 汇总各执行批次的核查结果（派生查询，按批次号稳定排序）。
// 口径：flagged/reviewing、confirmed、archived 三档互斥，归档记录不得计入已确认，
// 故各档合计不超过总数（pending/evaluating 记入总数但不计入任一档）。
func (r *QualityRepo) BatchSummaries(ctx context.Context, q Querier) ([]domain.BatchSummary, error) {
	rows, err := q.QueryContext(ctx, `SELECT batch_id, MAX(rule_version), COUNT(1),
		SUM(CASE WHEN status IN ('FLAGGED','REVIEWING') THEN 1 ELSE 0 END),
		SUM(CASE WHEN status = 'CONFIRMED' THEN 1 ELSE 0 END),
		SUM(CASE WHEN status = 'ARCHIVED' THEN 1 ELSE 0 END),
		AVG(score)
		FROM quality_checks GROUP BY batch_id ORDER BY batch_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.BatchSummary, 0)
	for rows.Next() {
		var s domain.BatchSummary
		if err := rows.Scan(&s.BatchID, &s.RuleVersion, &s.Total, &s.Flagged, &s.Confirmed, &s.Archived, &s.AvgScore); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanQuality(row rowScanner) (*domain.QualityCheck, error) {
	var c domain.QualityCheck
	var issues, createdAt, updatedAt string
	err := row.Scan(&c.ID, &c.BatchID, &c.RuleVersion, &c.TargetType, &c.TargetID, &c.Status,
		&c.Score, &issues, &c.Conclusion, &c.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("质量核查", "")
	}
	if err != nil {
		return nil, err
	}
	if issues != "" {
		if err := json.Unmarshal([]byte(issues), &c.Issues); err != nil {
			return nil, err
		}
	}
	if c.Issues == nil {
		c.Issues = []domain.QualityIssue{}
	}
	if c.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if c.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &c, nil
}
