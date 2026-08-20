package service

import (
	"context"
	"fmt"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// TaskService 承载任务流转：派单、开始、完成、核验与取消。
// 复测任务完成将联动关闭缺测区间（规则 R7/R10，事务用例）。
type TaskService struct {
	base *baseService
}

// AssignTask 任务派单。
func (s *TaskService) AssignTask(ctx context.Context, id, assignee string, version int64, actor string) (*domain.WorkTask, error) {
	return s.transition(ctx, id, domain.TaskAssigned, version, actor, assignee, "")
}

// StartTask 开始执行任务。
func (s *TaskService) StartTask(ctx context.Context, id string, version int64, actor string) (*domain.WorkTask, error) {
	return s.transition(ctx, id, domain.TaskInProgress, version, actor, "", "")
}

// VerifyTask 核验任务。
func (s *TaskService) VerifyTask(ctx context.Context, id string, version int64, actor string) (*domain.WorkTask, error) {
	return s.verifyTransition(ctx, id, version, actor)
}

func (s *TaskService) verifyTransition(ctx context.Context, id string, version int64, actor string) (*domain.WorkTask, error) {
	return s.transition(ctx, id, domain.TaskVerified, version, actor, "", "")
}

// CancelTask 取消任务。
func (s *TaskService) CancelTask(ctx context.Context, id string, version int64, actor, reason string) (*domain.WorkTask, error) {
	return s.transition(ctx, id, domain.TaskCancelled, version, actor, "", reason)
}

// CompleteTask 完成任务（事务用例）：
// 复测任务完成时校验规则 R10（存在时序合法的复测窗口）并联动关闭缺测区间（规则 R7）。
func (s *TaskService) CompleteTask(ctx context.Context, id string, version int64, actor, note string) (*domain.WorkTask, error) {
	var out *domain.WorkTask
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		t, err := s.base.repos.Tasks.GetByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if t.Version != version {
			return domain.Conflict("任务", id)
		}
		if err := t.Transition(domain.TaskDone, ""); err != nil {
			return err
		}
		if note != "" {
			t.Note = t.Note + " | " + note
		}
		t.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Tasks.Update(ctx, tx, t); err != nil {
			return err
		}
		if t.Type == domain.TaskRetest && t.RefType == "missing_interval" {
			if err := s.resolveMissing(ctx, tx, t.RefID, actor); err != nil {
				return err
			}
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "task", id, "任务完成 "+note); err != nil {
			return err
		}
		out = t
		return nil
	})
	return out, err
}

// resolveMissing 在任务完成事务内关闭缺测区间：
// 规则 R10 要求存在开始时间晚于原窗口结束时间的复测窗口，否则整体回滚。
func (s *TaskService) resolveMissing(ctx context.Context, tx store.Tx, intervalID, actor string) error {
	m, err := s.base.repos.Missing.GetByID(ctx, tx, intervalID)
	if err != nil {
		return err
	}
	g, err := s.base.repos.Gauges.GetByID(ctx, tx, m.GaugeID)
	if err != nil {
		return err
	}
	recent, err := s.base.repos.Windows.ListRecentBySection(ctx, tx, g.SectionID, 20)
	if err != nil {
		return err
	}
	found := false
	for _, w := range recent {
		if w.ID != m.WindowID && w.StartAt.After(m.EndAt) {
			found = true
			break
		}
	}
	if !found {
		return domain.RuleViolation("R10", "未找到时序合法的复测窗口，缺测区间禁止关闭")
	}
	if err := m.Transition(domain.MissingResolved, true); err != nil {
		return err
	}
	m.UpdatedAt = domain.NowUTC()
	if err := s.base.repos.Missing.Update(ctx, tx, m); err != nil {
		return err
	}
	return s.base.audit(ctx, tx, actor, domain.AuditTransition, "missing_interval", intervalID, "复测完成，缺测区间关闭")
}

// transition 为任务通用流转（派单/开始/核验/取消）。
func (s *TaskService) transition(ctx context.Context, id, next string, version int64, actor, assignee, note string) (*domain.WorkTask, error) {
	var out *domain.WorkTask
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		t, err := s.base.repos.Tasks.GetByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if t.Version != version {
			return domain.Conflict("任务", id)
		}
		if err := t.Transition(next, assignee); err != nil {
			return err
		}
		if note != "" {
			t.Note = t.Note + " | " + note
		}
		t.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Tasks.Update(ctx, tx, t); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "task", id,
			fmt.Sprintf("任务流转为 %s", next)); err != nil {
			return err
		}
		out = t
		return nil
	})
	return out, err
}

// WaiveMissing 豁免缺测区间（需说明理由）。
func (s *TaskService) WaiveMissing(ctx context.Context, intervalID string, version int64, actor, reason string) (*domain.MissingInterval, error) {
	if reason == "" {
		return nil, domain.Validation("豁免必须说明理由")
	}
	var out *domain.MissingInterval
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		m, err := s.base.repos.Missing.GetByID(ctx, tx, intervalID)
		if err != nil {
			return err
		}
		if m.Version != version {
			return domain.Conflict("缺测区间", intervalID)
		}
		if err := m.Transition(domain.MissingWaived, false); err != nil {
			return err
		}
		m.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Missing.Update(ctx, tx, m); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "missing_interval", intervalID, "豁免: "+reason); err != nil {
			return err
		}
		out = m
		return nil
	})
	return out, err
}
