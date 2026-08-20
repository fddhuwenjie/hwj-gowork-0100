package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// JobRepo 为后台任务仓储，任务持久化以支持进程重启恢复与重试。
type JobRepo struct{}

// NewJobRepo 构造后台任务仓储。
func NewJobRepo() *JobRepo { return &JobRepo{} }

// Create 插入后台任务。
func (r *JobRepo) Create(ctx context.Context, q Querier, j *domain.Job) error {
	_, err := q.ExecContext(ctx, `INSERT INTO jobs
		(id, type, payload, status, attempts, max_attempts, next_run_at, last_error, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		j.ID, j.Type, j.Payload, j.Status, j.Attempts, j.MaxAttempts,
		domain.FormatTime(j.NextRunAt), j.LastError,
		domain.FormatTime(j.CreatedAt), domain.FormatTime(j.UpdatedAt))
	return err
}

// GetByID 按主键查询后台任务。
func (r *JobRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.Job, error) {
	row := q.QueryRowContext(ctx, `SELECT id, type, payload, status, attempts, max_attempts, next_run_at, last_error, created_at, updated_at
		FROM jobs WHERE id = ?`, id)
	return scanJob(row)
}

// List 分页查询后台任务。
func (r *JobRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.Job], error) {
	if err := opts.Normalize(domain.JobSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.JobSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM jobs`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, type, payload, status, attempts, max_attempts, next_run_at, last_error, created_at, updated_at
		FROM jobs`+where+opts.OrderClause(domain.JobSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.Job, 0, limit)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *j)
	}
	return &domain.Paged[domain.Job]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// ClaimDue 原子认领一个到期任务：PENDING 且 next_run_at <= now，
// 置为 RUNNING 并递增 attempts。无到期任务返回 (nil, nil)。
// 通过单事务 UPDATE...RETURNING 语义模拟：先查后改，配合单连接串行执行保证安全。
func (r *JobRepo) ClaimDue(ctx context.Context, q Querier, now string) (*domain.Job, error) {
	row := q.QueryRowContext(ctx, `SELECT id FROM jobs
		WHERE status = 'PENDING' AND next_run_at <= ?
		ORDER BY next_run_at ASC, id ASC LIMIT 1`, now)
	var id string
	if err := row.Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	res, err := q.ExecContext(ctx, `UPDATE jobs SET status = 'RUNNING', attempts = attempts + 1, updated_at = ?
		WHERE id = ? AND status = 'PENDING'`, now, id)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil // 已被其他执行者认领
	}
	return r.GetByID(ctx, q, id)
}

// MarkResult 写入任务最终/中间结果。
func (r *JobRepo) MarkResult(ctx context.Context, q Querier, j *domain.Job) error {
	_, err := q.ExecContext(ctx, `UPDATE jobs SET
		status=?, attempts=?, next_run_at=?, last_error=?, updated_at=?
		WHERE id=?`,
		j.Status, j.Attempts, domain.FormatTime(j.NextRunAt), j.LastError,
		domain.FormatTime(j.UpdatedAt), j.ID)
	return err
}

// RequeueStale 将进程崩溃遗留的 RUNNING 任务重置为 PENDING（重启恢复）。
func (r *JobRepo) RequeueStale(ctx context.Context, q Querier) (int64, error) {
	res, err := q.ExecContext(ctx, `UPDATE jobs SET status = 'PENDING', attempts = 0, updated_at = ? WHERE status = 'RUNNING'`,
		domain.FormatTime(domain.NowUTC()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanJob(row rowScanner) (*domain.Job, error) {
	var j domain.Job
	var nextRunAt, createdAt, updatedAt string
	err := row.Scan(&j.ID, &j.Type, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts,
		&nextRunAt, &j.LastError, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("后台任务", "")
	}
	if err != nil {
		return nil, err
	}
	if j.NextRunAt, err = domain.ParseTime(nextRunAt); err != nil {
		return nil, err
	}
	if j.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if j.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &j, nil
}
