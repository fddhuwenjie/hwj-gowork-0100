package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"bridgemon/internal/jobs"
	"bridgemon/internal/store"
)

// Server 组合 HTTP 服务、后台任务执行器与数据库句柄，负责优雅关闭。
type Server struct {
	httpServer *http.Server
	worker     *jobs.Worker
	db         *store.DB
	logger     *slog.Logger
	shutdownTO time.Duration
}

// NewServer 构造服务实例。
func NewServer(addr string, handler http.Handler, worker *jobs.Worker, db *store.DB, logger *slog.Logger, shutdownTimeout time.Duration) *Server {
	return &Server{
		httpServer: &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		},
		worker:     worker,
		db:         db,
		logger:     logger,
		shutdownTO: shutdownTimeout,
	}
}

// Run 启动 HTTP 服务与后台任务执行器，阻塞直至 ctx 取消或监听失败；
// 退出前依次完成 HTTP 优雅关闭、worker 停止与数据库关闭。
func (s *Server) Run(ctx context.Context) error {
	s.worker.Start(ctx)
	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("HTTP 服务启动", "addr", s.httpServer.Addr)
		if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	select {
	case <-ctx.Done():
		s.logger.Info("收到退出信号，开始优雅关闭")
	case err := <-errCh:
		if err != nil {
			s.worker.Stop()
			_ = s.db.Close()
			return err
		}
		return nil
	}
	shCtx, cancel := context.WithTimeout(context.Background(), s.shutdownTO)
	defer cancel()
	if err := s.httpServer.Shutdown(shCtx); err != nil {
		s.logger.Error("HTTP 优雅关闭失败", "err", err)
	}
	s.worker.Stop()
	if err := s.db.Close(); err != nil {
		s.logger.Error("关闭数据库失败", "err", err)
		return err
	}
	s.logger.Info("服务已停止")
	return nil
}
