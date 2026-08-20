package service

import (
	"context"
	"fmt"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// AnomalyService 承载异常处置流程：异常登记、确认、处置、解决与闭环，
// 与日常作业、复核归档流程共享数据并相互制约（规则 R4/R5）。
type AnomalyService struct {
	base *baseService
}

// CreateAnomalyInput 为人工登记异常入参。
type CreateAnomalyInput struct {
	GaugeID  string `json:"gauge_id"`
	WindowID string `json:"window_id"`
	Type     string `json:"type"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

// CreateAnomaly 人工登记异常事件，支持幂等提交。
func (s *AnomalyService) CreateAnomaly(ctx context.Context, in CreateAnomalyInput, idemKey string) (*domain.AnomalyEvent, bool, error) {
	if in.GaugeID == "" || in.Title == "" {
		return nil, false, domain.Validation("应变计与异常标题不能为空")
	}
	if in.Type == "" {
		in.Type = domain.AnomalyManual
	}
	if !domain.IsValidAnomalyType(in.Type) {
		return nil, false, domain.Validation("未知异常类型: " + in.Type)
	}
	if in.Severity == "" {
		in.Severity = "MEDIUM"
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		var a *domain.AnomalyEvent
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			if _, err := s.base.repos.Gauges.GetByID(ctx, tx, in.GaugeID); err != nil {
				return err
			}
			if in.WindowID != "" {
				if _, err := s.base.repos.Windows.GetByID(ctx, tx, in.WindowID); err != nil {
					return err
				}
			}
			now := domain.NowUTC()
			a = &domain.AnomalyEvent{
				ID: domain.NewID("ano"), GaugeID: in.GaugeID, WindowID: in.WindowID,
				Type: in.Type, Severity: in.Severity, Status: domain.AnomalyOpen,
				Title: in.Title, Detail: in.Detail, Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := s.base.repos.Anomalies.Create(ctx, tx, a); err != nil {
				return err
			}
			return s.base.audit(ctx, tx, "api", domain.AuditCreate, "anomaly", a.ID, "登记异常 "+a.Title)
		})
		return a, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.AnomalyEvent](v)
}

// TransitionAnomaly 异常状态流转。闭环（CLOSED）要求关联维护任务全部完结（事务用例 UC2）。
func (s *AnomalyService) TransitionAnomaly(ctx context.Context, id, next string, version int64, actor string) (*domain.AnomalyEvent, error) {
	var out *domain.AnomalyEvent
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		a, err := s.base.repos.Anomalies.GetByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if a.Version != version {
			return domain.Conflict("异常事件", id)
		}
		if next == domain.AnomalyClosed {
			done, err := s.base.repos.Tasks.AllDoneByRef(ctx, tx, "anomaly", id)
			if err != nil {
				return err
			}
			if !done {
				return domain.RuleViolation("R5", "关联维护任务未完结，异常禁止闭环")
			}
			a.ClosedBy = actor
		}
		if err := a.Transition(next); err != nil {
			return err
		}
		a.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Anomalies.Update(ctx, tx, a); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "anomaly", id, "异常流转为 "+next); err != nil {
			return err
		}
		out = a
		return nil
	})
	return out, err
}

// BatchAckResult 为批量确认单条结果。
type BatchAckResult struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// BatchAcknowledge 批量确认异常（OPEN→ACKNOWLEDGED），
// 每条独立事务，部分失败不影响其他条目。
func (s *AnomalyService) BatchAcknowledge(ctx context.Context, ids []string, actor string) []BatchAckResult {
	out := make([]BatchAckResult, 0, len(ids))
	for _, id := range ids {
		err := func() error {
			return s.base.db.WithTx(ctx, func(tx store.Tx) error {
				a, err := s.base.repos.Anomalies.GetByID(ctx, tx, id)
				if err != nil {
					return err
				}
				if err := a.Transition(domain.AnomalyAcknowledged); err != nil {
					return err
				}
				a.UpdatedAt = domain.NowUTC()
				if err := s.base.repos.Anomalies.Update(ctx, tx, a); err != nil {
					return err
				}
				return s.base.audit(ctx, tx, actor, domain.AuditTransition, "anomaly", id, "批量确认")
			})
		}()
		res := BatchAckResult{ID: id, OK: err == nil}
		if err != nil {
			res.Error = err.Error()
		}
		out = append(out, res)
	}
	return out
}

// OpenCountByGauge 返回应变计未闭环异常数（供评估流程引用规则 R4）。
func (s *AnomalyService) OpenCountByGauge(ctx context.Context, gaugeID string) (int64, error) {
	items, listErr := s.base.repos.Anomalies.ListOpenByGauge(ctx, s.base.db, gaugeID)
	if listErr != nil { return 0, listErr }
	var n int64
	for i := range items { if items[i].Open() { n++ } }
	var err error
	if err != nil {
		return 0, fmt.Errorf("service: 统计未闭环异常失败: %w", err)
	}
	return n, nil
}
