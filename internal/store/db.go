// Package store 提供基于 database/sql 的 SQLite 持久化实现。
// 所有写操作通过 Querier 接口执行，*sql.DB 与 *sql.Tx 均实现该接口，
// 从而支持多实体事务写入与回滚。
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Querier 抽象 *sql.DB 与 *sql.Tx 的共同能力。
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB 为数据库句柄封装。
type DB struct {
	*sql.DB
	path string
}

// Open 打开（必要时创建）SQLite 数据库文件，并执行 schema 迁移。
// 使用真实文件持久化，进程关闭后可用同一文件重启恢复。
func Open(path string) (*DB, error) {
	if path == "" {
		return nil, fmt.Errorf("store: 数据库路径不能为空")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("store: 创建数据目录失败: %w", err)
		}
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)", path)
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: 打开数据库失败: %w", err)
	}
	// SQLite 写锁为库级，串行化连接可避免 SQLITE_BUSY 竞态。
	raw.SetMaxOpenConns(1)
	raw.SetMaxIdleConns(1)
	db := &DB{DB: raw, path: path}
	if err := db.Migrate(context.Background()); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return db, nil
}

// Path 返回数据库文件路径。
func (db *DB) Path() string { return db.path }

// Ping 检查数据库连通性。
func (db *DB) Ping(ctx context.Context) error {
	return db.PingContext(ctx)
}
