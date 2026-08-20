package service

import (
	"context"
	"fmt"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// QualityService 承载复核归档流程：质量核查执行（含执行批次与规则版本）、
// 疑点标记、人工复核、结论确认与归档。与异常处置流程相互制约：
// 规则 R4 未闭环异常禁止纳入评估，规则 R5 归档要求异常全部闭环。
type QualityService struct {
	base *baseService
}

// RunCheckInput 为执行质量核查入参。
type RunCheckInput struct {
	BatchID     string `json:"batch_id"`
	RuleVersion string `json:"rule_version"`
	TargetType  string `json:"target_type"` // window / section / gauge
	TargetID    string `json:"target_id"`
	Actor       string `json:"actor"`
}

// RunCheck 对目标执行质量核查（事务用例）：
// 同一事务内完成 PENDING→EVALUATING→(FLAGGED|CONFIRMED) 流转、
// 疑点记录落库；存在疑点时自动生成人工复核任务并进入 REVIEWING。
func (s *QualityService) RunCheck(ctx context.Context, in RunCheckInput, idemKey string) (*domain.QualityCheck, bool, error) {
	if !domain.IsValidQualityTarget(in.TargetType) {
		return nil, false, domain.Validation("核查对象类型仅支持 window/section/gauge")
	}
	if in.BatchID == "" {
		return nil, false, domain.Validation("执行批次不能为空")
	}
	rule, err := domain.GetRuleSet(in.RuleVersion)
	if err != nil {
		return nil, false, err
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		var out *domain.QualityCheck
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			now := domain.NowUTC()
			check := &domain.QualityCheck{
				ID: domain.NewID("qc"), BatchID: in.BatchID, RuleVersion: rule.Version,
				TargetType: in.TargetType, TargetID: in.TargetID,
				Status: domain.QualityPending, Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := s.base.repos.Quality.Create(ctx, tx, check); err != nil {
				return err
			}
			if err := check.Transition(domain.QualityEvaluating); err != nil {
				return err
			}
			score, issues, err := s.evaluate(ctx, tx, rule, in.TargetType, in.TargetID)
			if err != nil {
				return err
			}
			check.Score = score
			check.Issues = issues
			if len(issues) == 0 {
				if err := check.Transition(domain.QualityConfirmed); err != nil {
					return err
				}
				check.Conclusion = "自动核查通过"
			} else {
				if err := check.Transition(domain.QualityFlagged); err != nil {
					return err
				}
				if err := check.Transition(domain.QualityReviewing); err != nil {
					return err
				}
				task := &domain.WorkTask{
					ID: domain.NewID("tsk"), Type: domain.TaskReview, RefType: "quality_check", RefID: check.ID,
					Status: domain.TaskOpen, Note: fmt.Sprintf("核查发现 %d 项疑点，待人工复核", len(issues)),
					Version: 1, CreatedAt: now, UpdatedAt: now,
				}
				if err := s.base.repos.Tasks.Create(ctx, tx, task); err != nil {
					return err
				}
			}
			check.UpdatedAt = domain.NowUTC()
			if err := s.base.repos.Quality.Update(ctx, tx, check); err != nil {
				return err
			}
			if err := s.base.audit(ctx, tx, in.Actor, domain.AuditQualityRun, "quality_check", check.ID,
				fmt.Sprintf("批次 %s 核查得分 %.1f，疑点 %d 项", in.BatchID, score, len(issues))); err != nil {
				return err
			}
			out = check
			return nil
		})
		return out, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.QualityCheck](v)
}

// evaluate 依据目标类型收集数据并执行规则评估。
// 规则 R4：应变计存在未闭环异常时禁止纳入评估。
func (s *QualityService) evaluate(ctx context.Context, tx store.Tx, rule domain.RuleSet, targetType, targetID string) (float64, []domain.QualityIssue, error) {
	switch targetType {
	case "window":
		w, err := s.base.repos.Windows.GetByID(ctx, tx, targetID)
		if err != nil {
			return 0, nil, err
		}
		col, err := s.base.repos.Collectors.GetByID(ctx, tx, w.CollectorID)
		if err != nil {
			return 0, nil, err
		}
		env, err := s.base.repos.Env.LatestByWindow(ctx, tx, w.ID)
		if err != nil {
			return 0, nil, err
		}
		score, issues := domain.EvaluateWindow(rule, w, env, col.DriftThresholdMs)
		return score, issues, nil
	case "gauge":
		g, err := s.base.repos.Gauges.GetByID(ctx, tx, targetID)
		if err != nil {
			return 0, nil, err
		}
		open, err := s.base.repos.Anomalies.CountOpenByGauge(ctx, tx, g.ID)
		if err != nil {
			return 0, nil, err
		}
		if open > 0 {
			return 0, nil, domain.RuleViolation("R4",
				fmt.Sprintf("应变计 %s 存在 %d 条未闭环异常，禁止纳入评估", g.Code, open))
		}
		return s.evaluateSectionLatest(ctx, tx, rule, g.SectionID)
	case "section":
		return s.evaluateSectionLatest(ctx, tx, rule, targetID)
	}
	return 0, nil, domain.Validation("未知核查对象类型")
}

// evaluateSectionLatest 评估断面最近一次窗口。
func (s *QualityService) evaluateSectionLatest(ctx context.Context, tx store.Tx, rule domain.RuleSet, sectionID string) (float64, []domain.QualityIssue, error) {
	recent, err := latestSectionWindows(ctx, tx, s.base.repos, sectionID)
	if err != nil {
		return 0, nil, err
	}
	if len(recent) == 0 {
		return 0, nil, domain.RuleViolation("R2", "断面无采样窗口，无法评估")
	}
	w := recent[0]
	col, err := s.base.repos.Collectors.GetByID(ctx, tx, w.CollectorID)
	if err != nil {
		return 0, nil, err
	}
	env, err := s.base.repos.Env.LatestByWindow(ctx, tx, w.ID)
	if err != nil {
		return 0, nil, err
	}
	score, issues := domain.EvaluateWindow(rule, &w, env, col.DriftThresholdMs)
	return score, issues, nil
}

func latestSectionWindows(ctx context.Context, q store.Querier, repos *store.Repos, sectionID string) ([]domain.SamplingWindow, error) {
	return repos.Windows.ListRecentBySection(ctx, q, sectionID, 1)
}

// SubmitReviewInput 为人工复核结论入参（事务用例 UC3）。
type SubmitReviewInput struct {
	Approved   bool   `json:"approved"`
	Conclusion string `json:"conclusion"`
	Reviewer   string `json:"reviewer"`
}

// SubmitReview 提交人工复核结论：核查记录须处于 REVIEWING，
// 复核任务须已完结；通过后转为 CONFIRMED，退回则回到 FLAGGED 补充核查。
func (s *QualityService) SubmitReview(ctx context.Context, checkID string, in SubmitReviewInput) (*domain.QualityCheck, error) {
	if in.Reviewer == "" || in.Conclusion == "" {
		return nil, domain.Validation("复核人与复核结论不能为空")
	}
	var out *domain.QualityCheck
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		check, err := s.base.repos.Quality.GetByID(ctx, tx, checkID)
		if err != nil {
			return err
		}
		if check.Status != domain.QualityReviewing {
			return domain.InvalidTransition("质量核查", check.Status, "REVIEW")
		}
		done, err := s.base.repos.Tasks.AllDoneByRef(ctx, tx, "quality_check", checkID)
		if err != nil {
			return err
		}
		if !done {
			return domain.RuleViolation("R5", "复核任务未完结，禁止提交结论")
		}
		if in.Approved {
			if err := check.Transition(domain.QualityConfirmed); err != nil {
				return err
			}
		} else {
			if err := check.Transition(domain.QualityFlagged); err != nil {
				return err
			}
			// 退回补充核查时重新生成复核任务
			now := domain.NowUTC()
			task := &domain.WorkTask{
				ID: domain.NewID("tsk"), Type: domain.TaskReview, RefType: "quality_check", RefID: check.ID,
				Status: domain.TaskOpen, Note: "复核退回，补充核查: " + in.Conclusion,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := s.base.repos.Tasks.Create(ctx, tx, task); err != nil {
				return err
			}
		}
		check.Conclusion = in.Conclusion
		check.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Quality.Update(ctx, tx, check); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, in.Reviewer, domain.AuditReviewSubmit, "quality_check", checkID,
			fmt.Sprintf("复核结论 approved=%v: %s", in.Approved, in.Conclusion)); err != nil {
			return err
		}
		out = check
		return nil
	})
	return out, err
}

// Archive 归档核查记录（规则 R5：关联对象下异常全部闭环方可归档）。
func (s *QualityService) Archive(ctx context.Context, checkID string, version int64, actor string) (*domain.QualityCheck, error) {
	var out *domain.QualityCheck
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		check, err := s.base.repos.Quality.GetByID(ctx, tx, checkID)
		if err != nil {
			return err
		}
		if check.Version != version {
			return domain.Conflict("质量核查", checkID)
		}
		if check.Status != domain.QualityConfirmed {
			return domain.InvalidTransition("质量核查", check.Status, domain.QualityArchived)
		}
		gaugeID, err := s.gaugeOfTarget(ctx, tx, check)
		if err != nil {
			return err
		}
		if gaugeID != "" {
			open, err := s.base.repos.Anomalies.CountOpenByGauge(ctx, tx, gaugeID)
			if err != nil {
				return err
			}
			if open > 0 {
				return domain.RuleViolation("R5",
					fmt.Sprintf("存在 %d 条未闭环异常，禁止归档", open))
			}
		}
		if err := check.Transition(domain.QualityArchived); err != nil {
			return err
		}
		check.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Quality.Update(ctx, tx, check); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditArchive, "quality_check", checkID, "核查归档"); err != nil {
			return err
		}
		out = check
		return nil
	})
	return out, err
}

// gaugeOfTarget 依据核查对象定位关联应变计（用于归档前置校验）。
func (s *QualityService) gaugeOfTarget(ctx context.Context, tx store.Tx, check *domain.QualityCheck) (string, error) {
	switch check.TargetType {
	case "gauge":
		return check.TargetID, nil
	case "window":
		w, err := s.base.repos.Windows.GetByID(ctx, tx, check.TargetID)
		if err != nil {
			return "", err
		}
		gauges, err := s.base.repos.Gauges.ListBySection(ctx, tx, w.SectionID)
		if err != nil || len(gauges) == 0 {
			return "", err
		}
		return gauges[0].ID, nil
	default:
		return "", nil
	}
}
