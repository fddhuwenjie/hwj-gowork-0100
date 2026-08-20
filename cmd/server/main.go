// 桥梁应变监测数据质量核查服务入口。
// 配置来自环境变量 PORT 与 DB_PATH，详见 README。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bridgemon/internal/config"
	"bridgemon/internal/httpapi"
	"bridgemon/internal/jobs"
	"bridgemon/internal/service"
	"bridgemon/internal/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		// 容器健康检查：不依赖 curl/wget，直接探测本机健康端点。
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("服务退出", "err", err)
		os.Exit(1)
	}
}

// healthcheck 请求本机 /healthz，成功返回 0。
func healthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%s/healthz", port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "健康检查失败:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "健康检查状态码:", resp.StatusCode)
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := newLogger(cfg.LogLevel)

	db, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	logger.Info("数据库已打开", "path", cfg.DBPath)

	repos := store.NewRepos()
	svcs := service.NewServices(db, repos)
	worker := jobs.NewWorker(db, repos, svcs, cfg.JobPollInterval, cfg.JobWorkerCount, logger)

	handler := httpapi.NewHandler(svcs, repos, db, worker, logger)
	router := httpapi.NewRouter(handler, httpapi.StaticHandler())
	wrapped := httpapi.RecoverMiddleware(logger)(httpapi.LoggingMiddleware(logger)(router))

	srv := httpapi.NewServer(cfg.Addr(), wrapped, worker, db, logger, cfg.ShutdownTimeout)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return srv.Run(ctx)
}

// newLogger 按级别构造结构化 JSON 日志器。
func newLogger(level string) *slog.Logger {
	var lv slog.Level
	switch level {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lv}))
}
