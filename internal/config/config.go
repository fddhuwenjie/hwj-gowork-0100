// Package config 负责从环境变量加载服务配置。
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config 汇总服务运行所需的全部配置。
type Config struct {
	// Port 为 HTTP 监听端口，来自环境变量 PORT。
	Port int
	// DBPath 为 SQLite 数据库文件路径，来自环境变量 DB_PATH。
	DBPath string
	// ShutdownTimeout 为优雅关闭的最长等待时间。
	ShutdownTimeout time.Duration
	// JobPollInterval 为后台任务轮询间隔。
	JobPollInterval time.Duration
	// JobWorkerCount 为后台任务并发 worker 数。
	JobWorkerCount int
	// LogLevel 为结构化日志级别（debug/info/warn/error）。
	LogLevel string
}

// Load 从环境变量读取配置，缺省时使用默认值。
func Load() (*Config, error) {
	cfg := &Config{
		Port:            8080,
		DBPath:          "./data/bridgemon.db",
		ShutdownTimeout: 10 * time.Second,
		JobPollInterval: 500 * time.Millisecond,
		JobWorkerCount:  2,
		LogLevel:        "info",
	}
	if v := os.Getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p <= 0 || p > 65535 {
			return nil, fmt.Errorf("config: 非法 PORT 值 %q", v)
		}
		cfg.Port = p
	}
	if v := os.Getenv("DB_PATH"); v != "" {
		cfg.DBPath = v
	}
	if v := os.Getenv("SHUTDOWN_TIMEOUT_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("config: 非法 SHUTDOWN_TIMEOUT_SECONDS 值 %q", v)
		}
		cfg.ShutdownTimeout = time.Duration(n) * time.Second
	}
	if v := os.Getenv("JOB_POLL_INTERVAL_MS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 50 {
			return nil, fmt.Errorf("config: 非法 JOB_POLL_INTERVAL_MS 值 %q", v)
		}
		cfg.JobPollInterval = time.Duration(n) * time.Millisecond
	}
	if v := os.Getenv("JOB_WORKER_COUNT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > 32 {
			return nil, fmt.Errorf("config: 非法 JOB_WORKER_COUNT 值 %q", v)
		}
		cfg.JobWorkerCount = n
	}
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		switch v {
		case "debug", "info", "warn", "error":
			cfg.LogLevel = v
		default:
			return nil, fmt.Errorf("config: 非法 LOG_LEVEL 值 %q", v)
		}
	}
	return cfg, nil
}

// Addr 返回 HTTP 监听地址。
func (c *Config) Addr() string {
	return fmt.Sprintf(":%d", c.Port)
}
