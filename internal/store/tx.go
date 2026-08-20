package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Tx 为 *sql.Tx 的别名，供服务层事务回调签名使用。
type Tx = *sql.Tx

// WithTx 在事务中执行 fn；fn 返回错误则回滚，否则提交。
// 多实体写入必须通过该入口，保证原子性。
func (db *DB) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: 开启事务失败: %w", err)
	}
	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("store: 回滚失败: %v（原始错误: %w）", rbErr, err)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: 提交事务失败: %w", err)
	}
	return nil
}

// updateResult 处理乐观锁更新的结果：0 行受影响时区分“不存在”与“版本冲突”。
func updateResult(ctx context.Context, q Querier, res sql.Result, table, id string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: 读取影响行数失败: %w", err)
	}
	if n > 0 {
		return nil
	}
	var exists int
	row := q.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(1) FROM %s WHERE id = ?", table), id)
	if err := row.Scan(&exists); err != nil {
		return fmt.Errorf("store: 检查存在性失败: %w", err)
	}
	if exists == 0 {
		return errNotFound{table: table, id: id}
	}
	return errConflict{table: table, id: id}
}

// errNotFound 在 store 层标记不存在，由 helpers 转为领域错误。
type errNotFound struct{ table, id string }

func (e errNotFound) Error() string { return fmt.Sprintf("%s 不存在: %s", e.table, e.id) }

// errConflict 在 store 层标记版本冲突。
type errConflict struct{ table, id string }

func (e errConflict) Error() string { return fmt.Sprintf("%s 版本冲突: %s", e.table, e.id) }
