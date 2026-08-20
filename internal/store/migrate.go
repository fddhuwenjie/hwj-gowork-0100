package store

import (
	"context"
	"fmt"
)

// schemaStatements 定义全部持久化实体的建表语句。
// 共 12 张业务表：monitoring_sections、strain_gauges、data_collectors、
// sampling_windows、env_records、baselines、missing_intervals、anomaly_events、
// tasks、quality_checks、jobs、audit_records。
var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS monitoring_sections (
		id TEXT PRIMARY KEY,
		segment_code TEXT NOT NULL,
		segment_name TEXT NOT NULL,
		name TEXT NOT NULL,
		location TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'PLANNED',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_sections_segment ON monitoring_sections(segment_code)`,
	`CREATE INDEX IF NOT EXISTS idx_sections_status ON monitoring_sections(status)`,

	`CREATE TABLE IF NOT EXISTS data_collectors (
		id TEXT PRIMARY KEY,
		code TEXT NOT NULL UNIQUE,
		model TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'ACTIVE',
		drift_threshold_ms INTEGER NOT NULL DEFAULT 1000,
		last_drift_ms INTEGER NOT NULL DEFAULT 0,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,

	`CREATE TABLE IF NOT EXISTS strain_gauges (
		id TEXT PRIMARY KEY,
		section_id TEXT NOT NULL REFERENCES monitoring_sections(id),
		collector_id TEXT NOT NULL DEFAULT '',
		code TEXT NOT NULL UNIQUE,
		position TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'PENDING',
		initial_zero_done INTEGER NOT NULL DEFAULT 0,
		current_baseline_id TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_gauges_section ON strain_gauges(section_id)`,
	`CREATE INDEX IF NOT EXISTS idx_gauges_status ON strain_gauges(status)`,

	`CREATE TABLE IF NOT EXISTS baselines (
		id TEXT PRIMARY KEY,
		gauge_id TEXT NOT NULL REFERENCES strain_gauges(id),
		version_no INTEGER NOT NULL,
		kind TEXT NOT NULL,
		zero_value REAL NOT NULL,
		coeff REAL NOT NULL DEFAULT 1.0,
		operator TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		UNIQUE(gauge_id, version_no)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_baselines_gauge ON baselines(gauge_id)`,

	`CREATE TABLE IF NOT EXISTS sampling_windows (
		id TEXT PRIMARY KEY,
		section_id TEXT NOT NULL REFERENCES monitoring_sections(id),
		collector_id TEXT NOT NULL REFERENCES data_collectors(id),
		start_at TEXT NOT NULL,
		end_at TEXT NOT NULL,
		expected_count INTEGER NOT NULL,
		received_count INTEGER NOT NULL DEFAULT 0,
		missing_rate REAL NOT NULL DEFAULT 0,
		drift_ms INTEGER NOT NULL DEFAULT 0,
		env_flag TEXT NOT NULL DEFAULT 'NONE',
		status TEXT NOT NULL DEFAULT 'OPEN',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_windows_section ON sampling_windows(section_id)`,
	`CREATE INDEX IF NOT EXISTS idx_windows_collector ON sampling_windows(collector_id)`,
	`CREATE INDEX IF NOT EXISTS idx_windows_end ON sampling_windows(end_at)`,

	`CREATE TABLE IF NOT EXISTS env_records (
		id TEXT PRIMARY KEY,
		window_id TEXT NOT NULL REFERENCES sampling_windows(id),
		temperature REAL NOT NULL,
		humidity REAL NOT NULL,
		wind_speed REAL NOT NULL,
		in_range INTEGER NOT NULL DEFAULT 1,
		recorded_at TEXT NOT NULL,
		created_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_env_window ON env_records(window_id)`,

	`CREATE TABLE IF NOT EXISTS missing_intervals (
		id TEXT PRIMARY KEY,
		gauge_id TEXT NOT NULL REFERENCES strain_gauges(id),
		window_id TEXT NOT NULL REFERENCES sampling_windows(id),
		start_at TEXT NOT NULL,
		end_at TEXT NOT NULL,
		missing_rate REAL NOT NULL,
		status TEXT NOT NULL DEFAULT 'OPEN',
		retest_task_id TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE(gauge_id, window_id)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_missing_gauge ON missing_intervals(gauge_id)`,
	`CREATE INDEX IF NOT EXISTS idx_missing_status ON missing_intervals(status)`,

	`CREATE TABLE IF NOT EXISTS anomaly_events (
		id TEXT PRIMARY KEY,
		gauge_id TEXT NOT NULL REFERENCES strain_gauges(id),
		window_id TEXT NOT NULL DEFAULT '',
		type TEXT NOT NULL,
		severity TEXT NOT NULL DEFAULT 'MEDIUM',
		status TEXT NOT NULL DEFAULT 'OPEN',
		title TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		closed_by TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_anomaly_gauge ON anomaly_events(gauge_id)`,
	`CREATE INDEX IF NOT EXISTS idx_anomaly_status ON anomaly_events(status)`,

	`CREATE TABLE IF NOT EXISTS tasks (
		id TEXT PRIMARY KEY,
		type TEXT NOT NULL,
		ref_type TEXT NOT NULL,
		ref_id TEXT NOT NULL,
		assignee TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'OPEN',
		note TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_tasks_ref ON tasks(ref_type, ref_id)`,
	`CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status)`,

	`CREATE TABLE IF NOT EXISTS quality_checks (
		id TEXT PRIMARY KEY,
		batch_id TEXT NOT NULL,
		rule_version TEXT NOT NULL,
		target_type TEXT NOT NULL,
		target_id TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'PENDING',
		score REAL NOT NULL DEFAULT 0,
		issues TEXT NOT NULL DEFAULT '[]',
		conclusion TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_qc_batch ON quality_checks(batch_id)`,
	`CREATE INDEX IF NOT EXISTS idx_qc_target ON quality_checks(target_type, target_id)`,

	`CREATE TABLE IF NOT EXISTS jobs (
		id TEXT PRIMARY KEY,
		type TEXT NOT NULL,
		payload TEXT NOT NULL DEFAULT '{}',
		status TEXT NOT NULL DEFAULT 'PENDING',
		attempts INTEGER NOT NULL DEFAULT 0,
		max_attempts INTEGER NOT NULL DEFAULT 3,
		next_run_at TEXT NOT NULL,
		last_error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status, next_run_at)`,

	`CREATE TABLE IF NOT EXISTS audit_records (
		id TEXT PRIMARY KEY,
		actor TEXT NOT NULL DEFAULT 'system',
		action TEXT NOT NULL,
		entity_type TEXT NOT NULL,
		entity_id TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_audit_entity ON audit_records(entity_type, entity_id)`,
	`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_records(created_at)`,
}

// Migrate 执行 schema 迁移（幂等）。
func (db *DB) Migrate(ctx context.Context) error {
	for _, stmt := range schemaStatements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("store: 迁移失败: %w\n语句: %s", err, stmt)
		}
	}
	return nil
}
