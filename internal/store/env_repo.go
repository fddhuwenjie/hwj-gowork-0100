package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// EnvRepo 为环境参数记录仓储。
type EnvRepo struct{}

// NewEnvRepo 构造环境记录仓储。
func NewEnvRepo() *EnvRepo { return &EnvRepo{} }

// Create 插入环境记录。
func (r *EnvRepo) Create(ctx context.Context, q Querier, e *domain.EnvRecord) error {
	_, err := q.ExecContext(ctx, `INSERT INTO env_records
		(id, window_id, temperature, humidity, wind_speed, in_range, recorded_at, created_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		e.ID, e.WindowID, e.Temperature, e.Humidity, e.WindSpeed, boolToInt(e.InRange),
		domain.FormatTime(e.RecordedAt), domain.FormatTime(e.CreatedAt))
	return err
}

// GetByID 按主键查询环境记录。
func (r *EnvRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.EnvRecord, error) {
	row := q.QueryRowContext(ctx, `SELECT id, window_id, temperature, humidity, wind_speed, in_range, recorded_at, created_at
		FROM env_records WHERE id = ?`, id)
	return scanEnv(row)
}

// LatestByWindow 查询窗口最新一条环境记录。
func (r *EnvRepo) LatestByWindow(ctx context.Context, q Querier, windowID string) (*domain.EnvRecord, error) {
	row := q.QueryRowContext(ctx, `SELECT id, window_id, temperature, humidity, wind_speed, in_range, recorded_at, created_at
		FROM env_records WHERE window_id = ? ORDER BY recorded_at DESC, id DESC LIMIT 1`, windowID)
	e, err := scanEnv(row)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil // 无环境记录属正常场景
		}
		return nil, err
	}
	return e, nil
}

// List 分页查询环境记录。
func (r *EnvRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.EnvRecord], error) {
	if err := opts.Normalize(domain.EnvSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.EnvSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM env_records`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, window_id, temperature, humidity, wind_speed, in_range, recorded_at, created_at
		FROM env_records`+where+opts.OrderClause(domain.EnvSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.EnvRecord, 0, limit)
	for rows.Next() {
		e, err := scanEnv(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *e)
	}
	return &domain.Paged[domain.EnvRecord]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

func scanEnv(row rowScanner) (*domain.EnvRecord, error) {
	var e domain.EnvRecord
	var inRange int
	var recordedAt, createdAt string
	err := row.Scan(&e.ID, &e.WindowID, &e.Temperature, &e.Humidity, &e.WindSpeed, &inRange, &recordedAt, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("环境记录", "")
	}
	if err != nil {
		return nil, err
	}
	e.InRange = inRange != 0
	if e.RecordedAt, err = domain.ParseTime(recordedAt); err != nil {
		return nil, err
	}
	if e.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	return &e, nil
}
