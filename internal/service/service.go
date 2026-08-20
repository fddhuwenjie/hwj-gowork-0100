// Package service 承载业务用例编排：日常作业、异常处置、复核归档三条流程
// 共享同一持久化数据并相互制约。所有多实体写入均在事务中完成。
package service

import (
	"context"
	"encoding/json"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// Services 聚合全部业务服务。
type Services struct {
	Daily    *DailyService
	Anomaly  *AnomalyService
	Quality  *QualityService
	Task     *TaskService
	Query    *QueryService
	Overview *OverviewService
}

// NewServices 构造全部业务服务。
func NewServices(db *store.DB, repos *store.Repos) *Services {
	base := &baseService{db: db, repos: repos}
	return &Services{
		Daily:    &DailyService{base: base},
		Anomaly:  &AnomalyService{base: base},
		Quality:  &QualityService{base: base},
		Task:     &TaskService{base: base},
		Query:    &QueryService{base: base},
		Overview: &OverviewService{base: base},
	}
}

// baseService 为各流程服务共享的基础设施。
type baseService struct {
	db    *store.DB
	repos *store.Repos
}

// audit 在事务内写入审计记录。
func (s *baseService) audit(ctx context.Context, q store.Querier, actor, action, entityType, entityID, detail string) error {
	rec := &domain.AuditRecord{
		ID:         domain.NewID("aud"),
		Actor:      actor,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Detail:     detail,
		CreatedAt:  domain.NowUTC(),
	}
	return s.repos.Audit.Create(ctx, q, rec)
}

// idempotent 实现幂等提交：相同 key 的重复请求直接返回首次执行结果。
// 首次执行成功后，将响应快照持久化到审计存储，进程重启后依然有效。
func (s *baseService) idempotent(ctx context.Context, key string, fn func() (any, error)) (any, bool, error) {
	if key == "" {
		v, err := fn()
		return v, false, err
	}
	detail, found, err := s.repos.Audit.GetIdempotency(ctx, s.db, key)
	if err != nil {
		return nil, false, err
	}
	if found {
		var cached json.RawMessage
		if err := json.Unmarshal([]byte(detail), &cached); err == nil {
			return cached, true, nil
		}
	}
	v, err := fn()
	if err != nil {
		return nil, false, err
	}
	raw, mErr := json.Marshal(v)
	if mErr != nil {
		return nil, false, mErr
	}
	if sErr := s.repos.Audit.SaveIdempotency(ctx, s.db, key, string(raw)); sErr != nil {
		return nil, false, sErr
	}
	return v, false, nil
}
