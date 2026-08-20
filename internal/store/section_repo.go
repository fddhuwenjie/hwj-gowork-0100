package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// SectionRepo 为监测断面仓储。
type SectionRepo struct{}

// NewSectionRepo 构造断面仓储。
func NewSectionRepo() *SectionRepo { return &SectionRepo{} }

// Create 插入断面。
func (r *SectionRepo) Create(ctx context.Context, q Querier, s *domain.MonitoringSection) error {
	_, err := q.ExecContext(ctx, `INSERT INTO monitoring_sections
		(id, segment_code, segment_name, name, location, status, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		s.ID, s.SegmentCode, s.SegmentName, s.Name, s.Location, s.Status, s.Version,
		domain.FormatTime(s.CreatedAt), domain.FormatTime(s.UpdatedAt))
	if err != nil {
		if isUniqueErr(err) {
			return domain.Conflict("监测断面", s.ID)
		}
		return err
	}
	return nil
}

// GetByID 按主键查询断面。
func (r *SectionRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.MonitoringSection, error) {
	row := q.QueryRowContext(ctx, `SELECT id, segment_code, segment_name, name, location, status, version, created_at, updated_at
		FROM monitoring_sections WHERE id = ?`, id)
	return scanSection(row)
}

// List 分页查询断面，支持过滤与稳定排序。
func (r *SectionRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.MonitoringSection], error) {
	if err := opts.Normalize(domain.SectionSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.SectionSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM monitoring_sections`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, segment_code, segment_name, name, location, status, version, created_at, updated_at
		FROM monitoring_sections`+where+opts.OrderClause(domain.SectionSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.MonitoringSection, 0, limit)
	for rows.Next() {
		s, err := scanSection(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &domain.Paged[domain.MonitoringSection]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, nil
}

// Update 以乐观锁更新断面，版本不匹配返回冲突错误。
func (r *SectionRepo) Update(ctx context.Context, q Querier, s *domain.MonitoringSection) error {
	res, err := q.ExecContext(ctx, `UPDATE monitoring_sections SET
		segment_code=?, segment_name=?, name=?, location=?, status=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		s.SegmentCode, s.SegmentName, s.Name, s.Location, s.Status,
		domain.FormatTime(s.UpdatedAt), s.ID, s.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "monitoring_sections", s.ID); err != nil {
		return err
	}
	s.Version++
	return nil
}

// CountBySegment 统计各区段断面数量（派生汇总）。
func (r *SectionRepo) CountBySegment(ctx context.Context, q Querier) ([]SegmentStat, error) {
	rows, err := q.QueryContext(ctx, `SELECT segment_code, segment_name, COUNT(1),
		SUM(CASE WHEN status = 'ACTIVE' THEN 1 ELSE 0 END)
		FROM monitoring_sections GROUP BY segment_code, segment_name
		ORDER BY segment_code ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SegmentStat
	for rows.Next() {
		var st SegmentStat
		if err := rows.Scan(&st.SegmentCode, &st.SegmentName, &st.SectionCount, &st.ActiveCount); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// SegmentStat 为区段断面统计。
type SegmentStat struct {
	SegmentCode  string `json:"segment_code"`
	SegmentName  string `json:"segment_name"`
	SectionCount int64  `json:"section_count"`
	ActiveCount  int64  `json:"active_count"`
}

// rowScanner 统一 *sql.Row 与 *sql.Rows 的扫描接口。
type rowScanner interface {
	Scan(dest ...any) error
}

func scanSection(row rowScanner) (*domain.MonitoringSection, error) {
	var s domain.MonitoringSection
	var createdAt, updatedAt string
	err := row.Scan(&s.ID, &s.SegmentCode, &s.SegmentName, &s.Name, &s.Location,
		&s.Status, &s.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("监测断面", "")
	}
	if err != nil {
		return nil, err
	}
	if s.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if s.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &s, nil
}
