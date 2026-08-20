package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// TaskRepo 为任务（复测/维护/复核）仓储。
type TaskRepo struct{}

// NewTaskRepo 构造任务仓储。
func NewTaskRepo() *TaskRepo { return &TaskRepo{} }

// Create 插入任务。
func (r *TaskRepo) Create(ctx context.Context, q Querier, t *domain.WorkTask) error {
	_, err := q.ExecContext(ctx, `INSERT INTO tasks
		(id, type, ref_type, ref_id, assignee, status, note, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.Type, t.RefType, t.RefID, t.Assignee, t.Status, t.Note, t.Version,
		domain.FormatTime(t.CreatedAt), domain.FormatTime(t.UpdatedAt))
	return err
}

// GetByID 按主键查询任务。
func (r *TaskRepo) GetByID(ctx context.Context, q Querier, id string) (*domain.WorkTask, error) {
	row := q.QueryRowContext(ctx, `SELECT id, type, ref_type, ref_id, assignee, status, note, version, created_at, updated_at
		FROM tasks WHERE id = ?`, id)
	return scanTask(row)
}

// List 分页查询任务。
func (r *TaskRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.WorkTask], error) {
	if err := opts.Normalize(domain.TaskSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.TaskSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM tasks`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, type, ref_type, ref_id, assignee, status, note, version, created_at, updated_at
		FROM tasks`+where+opts.OrderClause(domain.TaskSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.WorkTask, 0, limit)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *t)
	}
	return &domain.Paged[domain.WorkTask]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// Update 以乐观锁更新任务。
func (r *TaskRepo) Update(ctx context.Context, q Querier, t *domain.WorkTask) error {
	res, err := q.ExecContext(ctx, `UPDATE tasks SET
		assignee=?, status=?, note=?, version=version+1, updated_at=?
		WHERE id=? AND version=?`,
		t.Assignee, t.Status, t.Note,
		domain.FormatTime(t.UpdatedAt), t.ID, t.Version)
	if err != nil {
		return err
	}
	if err := updateResult(ctx, q, res, "tasks", t.ID); err != nil {
		return err
	}
	t.Version++
	return nil
}

// ListByRef 查询关联对象的全部任务（按创建时间升序）。
func (r *TaskRepo) ListByRef(ctx context.Context, q Querier, refType, refID string) ([]domain.WorkTask, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, type, ref_type, ref_id, assignee, status, note, version, created_at, updated_at
		FROM tasks WHERE ref_type = ? AND ref_id = ? ORDER BY created_at ASC, id ASC`, refType, refID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.WorkTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// AllDoneByRef 判断关联对象下是否存在任务且全部完结（用于复核/闭环前置校验）。
func (r *TaskRepo) AllDoneByRef(ctx context.Context, q Querier, refType, refID string) (bool, error) {
	var pending int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM tasks
		WHERE ref_type = ? AND ref_id = ? AND status NOT IN ('DONE','VERIFIED','CANCELLED')`,
		refType, refID).Scan(&pending); err != nil {
		return false, err
	}
	return pending == 0, nil
}

func scanTask(row rowScanner) (*domain.WorkTask, error) {
	var t domain.WorkTask
	var createdAt, updatedAt string
	err := row.Scan(&t.ID, &t.Type, &t.RefType, &t.RefID, &t.Assignee, &t.Status, &t.Note,
		&t.Version, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("任务", "")
	}
	if err != nil {
		return nil, err
	}
	if t.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	if t.UpdatedAt, err = domain.ParseTime(updatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}
