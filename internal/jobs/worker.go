// Package jobs 实现可持久化的后台任务执行器：
// 任务落库后由 worker 轮询认领执行，失败按指数退避重试，
// 超过最大次数置为 DEAD；进程重启时遗留 RUNNING 任务自动恢复为 PENDING。
package jobs

import (
	"context"
	"errors"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"bridgemon/internal/domain"
	"bridgemon/internal/service"
	"bridgemon/internal/store"
)

// Handler 为任务类型对应的执行函数。
type Handler func(ctx context.Context, payload json.RawMessage) error

// Worker 为后台任务执行器。
type Worker struct {
	db       *store.DB
	repos    *store.Repos
	handlers map[string]Handler
	interval time.Duration
	workers  int
	logger   *slog.Logger
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewWorker 构造执行器并注册内置任务处理器。
func NewWorker(db *store.DB, repos *store.Repos, svcs *service.Services, interval time.Duration, workerCount int, logger *slog.Logger) *Worker {
	w := &Worker{
		db: db, repos: repos, interval: interval, workers: workerCount, logger: logger,
		handlers: map[string]Handler{},
	}
	w.handlers[domain.JobTypeAutoQualityCheck] = autoQualityCheckHandler(svcs)
	w.handlers[domain.JobTypeDriftScan] = driftScanHandler(svcs)
	w.handlers[domain.JobTypeMissingScan] = missingScanHandler(svcs)
	return w
}

// Enqueue 持久化一个新任务。
func (w *Worker) Enqueue(ctx context.Context, jobType string, payload any, maxAttempts int) (*domain.Job, error) {
	if !domain.IsValidJobType(jobType) {
		return nil, domain.Validation("未知后台任务类型: " + jobType)
	}
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	now := domain.NowUTC()
	j := &domain.Job{
		ID: domain.NewID("job"), Type: jobType, Payload: string(raw),
		Status: domain.JobPending, MaxAttempts: maxAttempts,
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := w.repos.Jobs.Create(ctx, w.db, j); err != nil {
		return nil, err
	}
	return j, nil
}

// Start 启动执行循环；重启恢复：遗留 RUNNING 任务重置为 PENDING。
func (w *Worker) Start(ctx context.Context) {
	ctx, w.cancel = context.WithCancel(ctx)
	if n, err := w.repos.Jobs.RequeueStale(ctx, w.db); err == nil && n > 0 {
		w.logger.Info("后台任务重启恢复", "requeued", n)
	}
	for i := 0; i < w.workers; i++ {
		w.wg.Add(1)
		go w.loop(ctx, i)
	}
}

// Stop 停止执行循环并等待在途任务结束。
func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}

func (w *Worker) loop(ctx context.Context, idx int) {
	defer w.wg.Done()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.tick(ctx, idx)
		}
	}
}

func (w *Worker) tick(ctx context.Context, idx int) {
	for {
		job, err := w.repos.Jobs.ClaimDue(ctx, w.db, domain.FormatTime(domain.NowUTC()))
		if err != nil {
			w.logger.Error("认领后台任务失败", "err", err)
			return
		}
		if job == nil {
			return
		}
		w.execute(ctx, job)
	}
}

func (w *Worker) execute(ctx context.Context, job *domain.Job) {
	h, ok := w.handlers[job.Type]
	if !ok {
		w.finish(job, domain.JobDead, "未注册的任务类型: "+job.Type)
		return
	}
	err := h(ctx, json.RawMessage(job.Payload))
	if err == nil {
		w.finish(job, domain.JobSucceeded, "")
		w.logger.Info("后台任务成功", "id", job.ID, "type", job.Type)
		return
	}
	w.logger.Warn("后台任务失败", "id", job.ID, "type", job.Type, "attempts", job.Attempts, "err", err)
	if shouldRetryJob(job, err) {
		job.NextRunAt = domain.NowUTC().Add(domain.Backoff(job.Attempts))
		w.finish(job, domain.JobPending, err.Error())
		return
	}
	w.finish(job, domain.JobDead, err.Error())
}

func shouldRetryJob(job *domain.Job, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return job.RetryableAfterTimeout()
	}
	return job.Retryable()
}

func (w *Worker) finish(job *domain.Job, status, lastErr string) {
	job.Status = status
	job.LastError = lastErr
	job.UpdatedAt = domain.NowUTC()
	if status == domain.JobSucceeded || status == domain.JobDead {
		job.NextRunAt = job.UpdatedAt
	}
	if err := w.repos.Jobs.MarkResult(context.Background(), w.db, job); err != nil {
		w.logger.Error("写入任务结果失败", "id", job.ID, "err", err)
	}
	rec := &domain.AuditRecord{
		ID: domain.NewID("aud"), Actor: "jobs", Action: domain.AuditJobRun,
		EntityType: "job", EntityID: job.ID,
		Detail:    "status=" + status + " err=" + lastErr,
		CreatedAt: domain.NowUTC(),
	}
	if err := w.repos.Audit.Create(context.Background(), w.db, rec); err != nil {
		w.logger.Error("写入任务审计失败", "id", job.ID, "err", err)
	}
}
