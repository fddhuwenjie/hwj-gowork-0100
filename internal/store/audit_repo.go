package store

import (
	"context"
	"database/sql"
	"errors"

	"bridgemon/internal/domain"
)

// AuditRepo 为审计记录仓储，同时承载 HTTP 幂等键的持久化。
type AuditRepo struct{}

// NewAuditRepo 构造审计仓储。
func NewAuditRepo() *AuditRepo { return &AuditRepo{} }

// Create 插入审计记录。
func (r *AuditRepo) Create(ctx context.Context, q Querier, a *domain.AuditRecord) error {
	_, err := q.ExecContext(ctx, `INSERT INTO audit_records
		(id, actor, action, entity_type, entity_id, detail, created_at)
		VALUES (?,?,?,?,?,?,?)`,
		a.ID, a.Actor, a.Action, a.EntityType, a.EntityID, a.Detail,
		domain.FormatTime(a.CreatedAt))
	return err
}

// List 分页查询审计记录。
func (r *AuditRepo) List(ctx context.Context, q Querier, opts domain.ListOpts) (*domain.Paged[domain.AuditRecord], error) {
	if err := opts.Normalize(domain.AuditSortable); err != nil {
		return nil, err
	}
	where, args := opts.WhereClause(domain.AuditSortable)
	var total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM audit_records`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit, offset := opts.LimitOffset()
	rows, err := q.QueryContext(ctx, `SELECT id, actor, action, entity_type, entity_id, detail, created_at
		FROM audit_records`+where+opts.OrderClause(domain.AuditSortable)+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.AuditRecord, 0, limit)
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *a)
	}
	return &domain.Paged[domain.AuditRecord]{Items: items, Total: total, Page: opts.Page, PageSize: opts.PageSize}, rows.Err()
}

// GetIdempotency 查询幂等键对应的历史响应，存在则返回 (detail, true, nil)。
func (r *AuditRepo) GetIdempotency(ctx context.Context, q Querier, key string) (string, bool, error) {
	var detail string
	err := q.QueryRowContext(ctx, `SELECT detail FROM audit_records
		WHERE entity_type = 'idempotency' AND entity_id = ?
		ORDER BY created_at ASC LIMIT 1`, key).Scan(&detail)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return detail, true, nil
}

// SaveIdempotency 持久化幂等键与响应快照。
func (r *AuditRepo) SaveIdempotency(ctx context.Context, q Querier, key, response string) error {
	rec := &domain.AuditRecord{
		ID:         domain.NewID("idem"),
		Actor:      "http",
		Action:     domain.AuditIdempotency,
		EntityType: "idempotency",
		EntityID:   key,
		Detail:     response,
		CreatedAt:  domain.NowUTC(),
	}
	return r.Create(ctx, q, rec)
}

func scanAudit(row rowScanner) (*domain.AuditRecord, error) {
	var a domain.AuditRecord
	var createdAt string
	err := row.Scan(&a.ID, &a.Actor, &a.Action, &a.EntityType, &a.EntityID, &a.Detail, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("审计记录", "")
	}
	if err != nil {
		return nil, err
	}
	if a.CreatedAt, err = domain.ParseTime(createdAt); err != nil {
		return nil, err
	}
	return &a, nil
}
