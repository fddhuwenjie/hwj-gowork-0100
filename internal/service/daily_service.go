package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"bridgemon/internal/domain"
	"bridgemon/internal/store"
)

// DailyService 承载日常作业流程：断面布设、应变计安装、零点标定、
// 采集仪配置、采样窗口创建、数据回传与环境参数关联。
type DailyService struct {
	base *baseService
}

// ---- 断面 ----

// CreateSectionInput 为断面布设入参。
type CreateSectionInput struct {
	SegmentCode string `json:"segment_code"`
	SegmentName string `json:"segment_name"`
	Name        string `json:"name"`
	Location    string `json:"location"`
}

// CreateSection 布设监测断面（初始状态 PLANNED），支持幂等提交。
func (s *DailyService) CreateSection(ctx context.Context, in CreateSectionInput, idemKey string) (*domain.MonitoringSection, bool, error) {
	if in.SegmentCode == "" || in.SegmentName == "" || in.Name == "" {
		return nil, false, domain.Validation("区段编码、区段名称与断面名称不能为空")
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		now := domain.NowUTC()
		sec := &domain.MonitoringSection{
			ID: domain.NewID("sec"), SegmentCode: in.SegmentCode, SegmentName: in.SegmentName,
			Name: in.Name, Location: in.Location, Status: domain.SectionPlanned,
			Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			if err := s.base.repos.Sections.Create(ctx, tx, sec); err != nil {
				return err
			}
			return s.base.audit(ctx, tx, "api", domain.AuditCreate, "section", sec.ID, "布设断面 "+sec.Name)
		})
		return sec, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.MonitoringSection](v)
}

// TransitionSection 断面状态流转；退役断面要求无在役应变计（跨实体规则）。
func (s *DailyService) TransitionSection(ctx context.Context, id, next string, version int64, actor string) (*domain.MonitoringSection, error) {
	var out *domain.MonitoringSection
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		sec, err := s.base.repos.Sections.GetByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if sec.Version != version {
			return domain.Conflict("监测断面", id)
		}
		if err := sec.Transition(next); err != nil {
			return err
		}
		if next == domain.SectionRetired {
			gauges, err := s.base.repos.Gauges.ListBySection(ctx, tx, id)
			if err != nil {
				return err
			}
			for _, g := range gauges {
				if g.Status != domain.GaugeRetired {
					return domain.RuleViolation("R9", "断面下存在未报废应变计，禁止退役")
				}
			}
		}
		sec.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Sections.Update(ctx, tx, sec); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "section", id, "状态流转为 "+next); err != nil {
			return err
		}
		out = sec
		return nil
	})
	return out, err
}

// ---- 采集仪 ----

// CreateCollectorInput 为采集仪注册入参。
type CreateCollectorInput struct {
	Code             string `json:"code"`
	Model            string `json:"model"`
	DriftThresholdMs int64  `json:"drift_threshold_ms"`
}

// CreateCollector 注册采集仪，支持幂等提交。
func (s *DailyService) CreateCollector(ctx context.Context, in CreateCollectorInput, idemKey string) (*domain.DataCollector, bool, error) {
	if in.Code == "" {
		return nil, false, domain.Validation("采集仪编码不能为空")
	}
	if in.DriftThresholdMs <= 0 {
		in.DriftThresholdMs = 1000
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		now := domain.NowUTC()
		c := &domain.DataCollector{
			ID: domain.NewID("col"), Code: in.Code, Model: in.Model,
			Status: domain.CollectorActive, DriftThresholdMs: in.DriftThresholdMs,
			Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			if err := s.base.repos.Collectors.Create(ctx, tx, c); err != nil {
				return err
			}
			return s.base.audit(ctx, tx, "api", domain.AuditCreate, "collector", c.ID, "注册采集仪 "+c.Code)
		})
		return c, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.DataCollector](v)
}

// ReportDriftInput 为采集仪时钟漂移上报入参（事务用例 UC4）。
type ReportDriftInput struct {
	DriftMs int64  `json:"drift_ms"`
	Actor   string `json:"actor"`
}

// ReportDrift 上报采集仪时钟漂移：漂移超阈值时，同事务内为该采集仪
// 绑定的每只在役应变计生成时钟漂移异常（去重）并创建维护任务。
func (s *DailyService) ReportDrift(ctx context.Context, collectorID string, in ReportDriftInput) (*domain.DataCollector, error) {
	var out *domain.DataCollector
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		c, err := s.base.repos.Collectors.GetByID(ctx, tx, collectorID)
		if err != nil {
			return err
		}
		c.LastDriftMs = in.DriftMs
		c.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Collectors.Update(ctx, tx, c); err != nil {
			return err
		}
		if driftRequiresWork(c, in.DriftMs) {
			gauges, err := s.gaugesOfCollector(ctx, tx, collectorID)
			if err != nil {
				return err
			}
			now := domain.NowUTC()
			for _, g := range gauges {
				if g.Status != domain.GaugeActive && g.Status != domain.GaugeSuspended {
					continue
				}
				dup, err := s.base.repos.Anomalies.ExistsSimilarOpen(ctx, tx, g.ID, "", domain.AnomalyClockDrift)
				if err != nil {
					return err
				}
				if dup {
					continue
				}
				a := &domain.AnomalyEvent{
					ID: domain.NewID("ano"), GaugeID: g.ID, Type: domain.AnomalyClockDrift,
					Severity: "HIGH", Status: domain.AnomalyOpen,
					Title: fmt.Sprintf("采集仪 %s 时钟漂移 %dms 超阈值", c.Code, in.DriftMs),
					Detail:  fmt.Sprintf("阈值 %dms，实测 %dms", c.DriftThresholdMs, in.DriftMs),
					Version: 1, CreatedAt: now, UpdatedAt: now,
				}
				if err := s.base.repos.Anomalies.Create(ctx, tx, a); err != nil {
					return err
				}
				task := &domain.WorkTask{
					ID: domain.NewID("tsk"), Type: domain.TaskMaintenance, RefType: "anomaly", RefID: a.ID,
					Status: domain.TaskOpen, Note: "校准时钟并检查同步链路", Version: 1, CreatedAt: now, UpdatedAt: now,
				}
				if err := s.base.repos.Tasks.Create(ctx, tx, task); err != nil {
					return err
				}
			}
			if err := s.base.audit(ctx, tx, in.Actor, domain.AuditDriftReport, "collector", collectorID,
				fmt.Sprintf("漂移 %dms 超阈值，已生成异常与维护任务", in.DriftMs)); err != nil {
				return err
			}
		}
		out = c
		return nil
	})
	return out, err
}

// SetCollectorStatus 变更采集仪运行状态。
func (s *DailyService) SetCollectorStatus(ctx context.Context, id, status string, version int64, actor string) (*domain.DataCollector, error) {
	var out *domain.DataCollector
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		c, err := s.base.repos.Collectors.GetByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Version != version {
			return domain.Conflict("数据采集仪", id)
		}
		if err := c.SetStatus(status); err != nil {
			return err
		}
		c.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Collectors.Update(ctx, tx, c); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "collector", id, "状态流转为 "+status); err != nil {
			return err
		}
		out = c
		return nil
	})
	return out, err
}

func driftRequiresWork(c *domain.DataCollector, driftMs int64) bool {
	if driftMs == 0 {
		return false
	}
	return c.DriftExceeded(driftMs)
}

func (s *DailyService) gaugesOfCollector(ctx context.Context, q store.Querier, collectorID string) ([]domain.StrainGauge, error) {
	opts := domain.ListOpts{Page: 1, PageSize: 200, Sort: "code", Order: "asc",
		Filters: map[string]string{"collector_id": collectorID}}
	p, err := s.base.repos.Gauges.List(ctx, q, opts)
	if err != nil {
		return nil, err
	}
	return p.Items, nil
}

// ---- 应变计与基线 ----

// InstallGaugeInput 为应变计安装入参。
type InstallGaugeInput struct {
	SectionID   string `json:"section_id"`
	CollectorID string `json:"collector_id"`
	Code        string `json:"code"`
	Position    string `json:"position"`
}

// InstallGauge 在断面上安装应变计（规则 R9：断面必须为 ACTIVE），支持幂等提交。
func (s *DailyService) InstallGauge(ctx context.Context, in InstallGaugeInput, idemKey string) (*domain.StrainGauge, bool, error) {
	if in.SectionID == "" || in.Code == "" {
		return nil, false, domain.Validation("断面与应变计编码不能为空")
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		var g *domain.StrainGauge
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			sec, err := s.base.repos.Sections.GetByID(ctx, tx, in.SectionID)
			if err != nil {
				return err
			}
			if sec.Status != domain.SectionActive {
				return domain.RuleViolation("R9", "断面未处于 ACTIVE 状态，禁止安装应变计")
			}
			if in.CollectorID != "" {
				col, err := s.base.repos.Collectors.GetByID(ctx, tx, in.CollectorID)
				if err != nil {
					return err
				}
				if col.Status == domain.CollectorOffline {
					return domain.RuleViolation("R6", "采集仪已停用，禁止绑定")
				}
			}
			now := domain.NowUTC()
			g = &domain.StrainGauge{
				ID: domain.NewID("gag"), SectionID: in.SectionID, CollectorID: in.CollectorID,
				Code: in.Code, Position: in.Position, Status: domain.GaugeInstalled,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := s.base.repos.Gauges.Create(ctx, tx, g); err != nil {
				return err
			}
			return s.base.audit(ctx, tx, "api", domain.AuditCreate, "gauge", g.ID, "安装应变计 "+g.Code)
		})
		return g, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.StrainGauge](v)
}

// AddBaselineInput 为零点标定/校准入参。
type AddBaselineInput struct {
	Kind      string  `json:"kind"`
	ZeroValue float64 `json:"zero_value"`
	Coeff     float64 `json:"coeff"`
	Operator  string  `json:"operator"`
	Note      string  `json:"note"`
}

// AddBaseline 为应变计登记新基线版本（规则 R8：版本号自动递增并成为当前基线；
// 规则 R1：INITIAL_ZERO 完成后置 initial_zero_done）。与应变计更新同事务提交。
func (s *DailyService) AddBaseline(ctx context.Context, gaugeID string, in AddBaselineInput) (*domain.Baseline, error) {
	var out *domain.Baseline
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		g, err := s.base.repos.Gauges.GetByID(ctx, tx, gaugeID)
		if err != nil {
			return err
		}
		if g.Status == domain.GaugeRetired {
			return domain.RuleViolation("R1", "应变计已报废，禁止标定")
		}
		if in.Kind == "" {
			in.Kind = domain.BaselineInitialZero
		}
		if in.Kind == domain.BaselineInitialZero && g.InitialZeroDone {
			return domain.RuleViolation("R1", "初始零点已标定，后续标定请使用 RECALIBRATION")
		}
		nextNo, err := s.base.repos.Baselines.NextVersionNo(ctx, tx, gaugeID)
		if err != nil {
			return err
		}
		b := &domain.Baseline{
			ID: domain.NewID("bas"), GaugeID: gaugeID, VersionNo: nextNo,
			Kind: in.Kind, ZeroValue: in.ZeroValue, Coeff: in.Coeff,
			Operator: in.Operator, Note: in.Note, CreatedAt: domain.NowUTC(),
		}
		if err := b.Validate(); err != nil {
			return err
		}
		if err := s.base.repos.Baselines.Create(ctx, tx, b); err != nil {
			return err
		}
		g.CurrentBaselineID = b.ID
		if in.Kind == domain.BaselineInitialZero {
			g.InitialZeroDone = true
		}
		g.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Gauges.Update(ctx, tx, g); err != nil {
			return err
		}
		if err := s.base.audit(ctx, tx, in.Operator, domain.AuditBaseline, "gauge", gaugeID,
			fmt.Sprintf("登记基线 v%d(%s)", nextNo, in.Kind)); err != nil {
			return err
		}
		out = b
		return nil
	})
	return out, err
}

// TransitionGauge 应变计状态流转（规则 R1 由领域层强制）。
// 退役（RETIRED）时在同一事务内级联取消该应变计的未完结任务（跨实体制约）。
func (s *DailyService) TransitionGauge(ctx context.Context, id, next string, version int64, actor string) (*domain.StrainGauge, error) {
	var out *domain.StrainGauge
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		g, err := s.base.repos.Gauges.GetByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if g.Version != version {
			return domain.Conflict("应变计", id)
		}
		if err := g.Transition(next); err != nil {
			return err
		}
		g.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Gauges.Update(ctx, tx, g); err != nil {
			return err
		}
		if next == domain.GaugeRetired {
			if err := s.cancelOpenWork(ctx, tx, g.ID); err != nil {
				return err
			}
		}
		if err := s.base.audit(ctx, tx, actor, domain.AuditTransition, "gauge", id, "状态流转为 "+next); err != nil {
			return err
		}
		out = g
		return nil
	})
	return out, err
}

// cancelOpenWork 级联取消应变计未完结的复测/维护任务。
func (s *DailyService) cancelOpenWork(ctx context.Context, tx store.Tx, gaugeID string) error {
	intervals, err := s.base.repos.Missing.ListUnresolvedByGauge(ctx, tx, gaugeID)
	if err != nil {
		return err
	}
	refs := []string{}
	for _, m := range intervals {
		if m.RetestTaskID != "" {
			refs = append(refs, m.RetestTaskID)
		}
	}
	anomalies, err := s.base.repos.Anomalies.ListOpenByGauge(ctx, tx, gaugeID)
	if err != nil {
		return err
	}
	for _, a := range anomalies {
		tasks, err := s.base.repos.Tasks.ListByRef(ctx, tx, "anomaly", a.ID)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			refs = append(refs, t.ID)
		}
	}
	for _, taskID := range refs {
		t, err := s.base.repos.Tasks.GetByID(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if t.Status != domain.TaskOpen && t.Status != domain.TaskAssigned && t.Status != domain.TaskInProgress {
			continue
		}
		if err := t.Transition(domain.TaskCancelled, ""); err != nil {
			return err
		}
		t.Note = t.Note + " | 应变计退役，任务取消"
		t.UpdatedAt = domain.NowUTC()
		if err := s.base.repos.Tasks.Update(ctx, tx, t); err != nil {
			return err
		}
	}
	return nil
}

// ---- 采样窗口与数据回传 ----

// CreateWindowInput 为采样窗口创建入参。
type CreateWindowInput struct {
	SectionID     string    `json:"section_id"`
	CollectorID   string    `json:"collector_id"`
	StartAt       time.Time `json:"start_at"`
	EndAt         time.Time `json:"end_at"`
	ExpectedCount int64     `json:"expected_count"`
	IsRetest      bool      `json:"is_retest"` // 复测窗口须满足规则 R10
}

// CreateWindow 创建采样窗口（规则 R9：断面 ACTIVE；规则 R10：复测窗口时序校验）。
func (s *DailyService) CreateWindow(ctx context.Context, in CreateWindowInput, idemKey string) (*domain.SamplingWindow, bool, error) {
	if in.SectionID == "" || in.CollectorID == "" {
		return nil, false, domain.Validation("断面与采集仪不能为空")
	}
	if !in.EndAt.After(in.StartAt) {
		return nil, false, domain.Validation("窗口结束时间必须晚于开始时间")
	}
	if in.ExpectedCount <= 0 {
		return nil, false, domain.Validation("应收样本数必须为正整数")
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		var w *domain.SamplingWindow
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			sec, err := s.base.repos.Sections.GetByID(ctx, tx, in.SectionID)
			if err != nil {
				return err
			}
			if sec.Status != domain.SectionActive {
				return domain.RuleViolation("R9", "断面未处于 ACTIVE 状态，禁止创建采样窗口")
			}
			col, err := s.base.repos.Collectors.GetByID(ctx, tx, in.CollectorID)
			if err != nil {
				return err
			}
			if col.Status == domain.CollectorOffline {
				return domain.RuleViolation("R6", "采集仪已停用，禁止创建采样窗口")
			}
			if in.IsRetest {
				recent, err := s.base.repos.Windows.ListRecentBySection(ctx, tx, in.SectionID, 1)
				if err != nil {
					return err
				}
				if len(recent) > 0 && !in.StartAt.After(recent[0].EndAt) {
					return domain.RuleViolation("R10", "复测窗口开始时间必须晚于原窗口结束时间")
				}
			}
			now := domain.NowUTC()
			w = &domain.SamplingWindow{
				ID: domain.NewID("win"), SectionID: in.SectionID, CollectorID: in.CollectorID,
				StartAt: in.StartAt, EndAt: in.EndAt, ExpectedCount: in.ExpectedCount,
				EnvFlag: domain.EnvFlagNone, Status: domain.WindowOpen,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := s.base.repos.Windows.Create(ctx, tx, w); err != nil {
				return err
			}
			return s.base.audit(ctx, tx, "api", domain.AuditCreate, "window", w.ID, "创建采样窗口")
		})
		return w, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.SamplingWindow](v)
}

// IngestInput 为数据回传入参（事务用例 UC1）。
type IngestInput struct {
	ReceivedCount int64 `json:"received_count"`
	DriftMs       int64 `json:"drift_ms"`
	RuleVersion   string `json:"rule_version"`
}

// IngestWindow 处理窗口数据回传，在同一事务内：
// 1) 更新窗口计数、缺失率与状态；
// 2) 缺失率超阈值时为断面在测应变计生成缺测区间、复测任务与缺失异常（规则 R2）。
func (s *DailyService) IngestWindow(ctx context.Context, windowID string, in IngestInput, idemKey string) (*domain.SamplingWindow, bool, error) {
	if in.ReceivedCount < 0 {
		return nil, false, domain.Validation("实收样本数不能为负数")
	}
	v, _, err := s.base.idempotent(ctx, idemKey, func() (any, error) {
		var out *domain.SamplingWindow
		err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
			w, err := s.base.repos.Windows.GetByID(ctx, tx, windowID)
			if err != nil {
				return err
			}
			if w.Status != domain.WindowOpen && w.Status != domain.WindowIncomplete {
				return domain.InvalidTransition("采样窗口", w.Status, "INGEST")
			}
			if in.ReceivedCount > w.ExpectedCount {
				return domain.Validation("实收样本数不能超过应收样本数")
			}
			rule, err := domain.GetRuleSet(in.RuleVersion)
			if err != nil {
				return err
			}
			w.ReceivedCount = in.ReceivedCount
			w.DriftMs = in.DriftMs
			w.RecomputeMissing()
			var next string
			if w.MissingRate > rule.MissingRateMax {
				next = domain.WindowIncomplete
			} else {
				next = domain.WindowComplete
			}
			if err := w.Transition(next); err != nil {
				return err
			}
			w.UpdatedAt = domain.NowUTC()
			if err := s.base.repos.Windows.Update(ctx, tx, w); err != nil {
				return err
			}
			if next == domain.WindowIncomplete {
				if err := s.createMissingCascade(ctx, tx, w, rule); err != nil {
					return err
				}
			}
			if err := s.base.audit(ctx, tx, "collector", domain.AuditIngest, "window", windowID,
				fmt.Sprintf("回传 %d/%d，缺失率 %.2f%%", in.ReceivedCount, w.ExpectedCount, w.MissingRate*100)); err != nil {
				return err
			}
			out = w
			return nil
		})
		return out, err
	})
	if err != nil {
		return nil, false, err
	}
	return decodeReplay[domain.SamplingWindow](v)
}

// createMissingCascade 在回传事务内为断面全部在测应变计生成缺测区间、
// 复测任务与缺失异常（均已去重），任一失败则整体回滚。
func (s *DailyService) createMissingCascade(ctx context.Context, tx store.Tx, w *domain.SamplingWindow, rule domain.RuleSet) error {
	gauges, err := s.base.repos.Gauges.ListBySection(ctx, tx, w.SectionID)
	if err != nil {
		return err
	}
	now := domain.NowUTC()
	for _, g := range gauges {
		if g.Status != domain.GaugeActive {
			continue
		}
		existing, _ := s.findMissing(ctx, tx, g.ID, w.ID)
		if existing != nil {
			continue
		}
		interval := &domain.MissingInterval{
			ID: domain.NewID("mis"), GaugeID: g.ID, WindowID: w.ID,
			StartAt: w.StartAt, EndAt: w.EndAt, MissingRate: w.MissingRate,
			Status: domain.MissingRetesting, Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		task := &domain.WorkTask{
			ID: domain.NewID("tsk"), Type: domain.TaskRetest, RefType: "missing_interval", RefID: interval.ID,
			Status: domain.TaskOpen,
			Note:   fmt.Sprintf("缺失率 %.2f%% 超阈值 %.2f%%，须复测", w.MissingRate*100, rule.MissingRateMax*100),
			Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.base.repos.Tasks.Create(ctx, tx, task); err != nil {
			return err
		}
		interval.RetestTaskID = task.ID
		if err := s.base.repos.Missing.Create(ctx, tx, interval); err != nil {
			return err
		}
		dup, err := s.base.repos.Anomalies.ExistsSimilarOpen(ctx, tx, g.ID, w.ID, domain.AnomalyMissingData)
		if err != nil {
			return err
		}
		if !dup {
			a := &domain.AnomalyEvent{
				ID: domain.NewID("ano"), GaugeID: g.ID, WindowID: w.ID, Type: domain.AnomalyMissingData,
				Severity: "HIGH", Status: domain.AnomalyOpen,
				Title:   fmt.Sprintf("应变计 %s 窗口缺失率 %.2f%%", g.Code, w.MissingRate*100),
				Detail:  task.Note,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := s.base.repos.Anomalies.Create(ctx, tx, a); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *DailyService) findMissing(ctx context.Context, tx store.Tx, gaugeID, windowID string) (*domain.MissingInterval, error) {
	opts := domain.ListOpts{Page: 1, PageSize: 1, Sort: "created_at", Order: "desc",
		Filters: map[string]string{"gauge_id": gaugeID, "window_id": windowID}}
	p, err := s.base.repos.Missing.List(ctx, tx, opts)
	if err != nil || len(p.Items) == 0 {
		return nil, err
	}
	return &p.Items[0], nil
}

// BatchIngestResult 为批量回传单条结果。
type BatchIngestResult struct {
	WindowID string `json:"window_id"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

// BatchIngest 批量数据回传：每条独立事务，部分失败不影响其他条目。
func (s *DailyService) BatchIngest(ctx context.Context, items map[string]IngestInput) []BatchIngestResult {
	out := make([]BatchIngestResult, 0, len(items))
	for windowID, in := range items {
		_, _, err := s.IngestWindow(ctx, windowID, in, "")
		res := BatchIngestResult{WindowID: windowID, OK: err == nil}
		if err != nil {
			res.Error = err.Error()
		}
		out = append(out, res)
	}
	return out
}

// ---- 环境参数 ----

// AttachEnvInput 为环境参数关联入参。
type AttachEnvInput struct {
	Temperature float64   `json:"temperature"`
	Humidity    float64   `json:"humidity"`
	WindSpeed   float64   `json:"wind_speed"`
	RecordedAt  time.Time `json:"recorded_at"`
	RuleVersion string    `json:"rule_version"`
}

// AttachEnv 关联环境参数到采样窗口（规则 R3：超范围数据必须标记）。
// 超范围时同事务更新窗口 env_flag 并生成环境异常（去重）。
func (s *DailyService) AttachEnv(ctx context.Context, windowID string, in AttachEnvInput) (*domain.EnvRecord, error) {
	var out *domain.EnvRecord
	err := s.base.db.WithTx(ctx, func(tx store.Tx) error {
		w, err := s.base.repos.Windows.GetByID(ctx, tx, windowID)
		if err != nil {
			return err
		}
		rule, err := domain.GetRuleSet(in.RuleVersion)
		if err != nil {
			return err
		}
		if in.RecordedAt.IsZero() {
			in.RecordedAt = domain.NowUTC()
		}
		rec := &domain.EnvRecord{
			ID: domain.NewID("env"), WindowID: windowID,
			Temperature: in.Temperature, Humidity: in.Humidity, WindSpeed: in.WindSpeed,
			RecordedAt: in.RecordedAt, CreatedAt: domain.NowUTC(),
		}
		rec.EvaluateRange(rule)
		if err := s.base.repos.Env.Create(ctx, tx, rec); err != nil {
			return err
		}
		if !rec.InRange {
			w.EnvFlag = domain.EnvFlagOutOfRange
			w.UpdatedAt = domain.NowUTC()
			if err := s.base.repos.Windows.Update(ctx, tx, w); err != nil {
				return err
			}
			gauges, err := s.base.repos.Gauges.ListBySection(ctx, tx, w.SectionID)
			if err != nil {
				return err
			}
			now := domain.NowUTC()
			for _, g := range gauges {
				if g.Status != domain.GaugeActive {
					continue
				}
				dup, err := s.base.repos.Anomalies.ExistsSimilarOpen(ctx, tx, g.ID, windowID, domain.AnomalyEnvOutOfRange)
				if err != nil {
					return err
				}
				if dup {
					continue
				}
				a := &domain.AnomalyEvent{
					ID: domain.NewID("ano"), GaugeID: g.ID, WindowID: windowID, Type: domain.AnomalyEnvOutOfRange,
					Severity: "MEDIUM", Status: domain.AnomalyOpen,
					Title: fmt.Sprintf("环境参数超范围: 温度 %.1f 湿度 %.1f 风速 %.1f", in.Temperature, in.Humidity, in.WindSpeed),
					Version: 1, CreatedAt: now, UpdatedAt: now,
				}
				if err := s.base.repos.Anomalies.Create(ctx, tx, a); err != nil {
					return err
				}
			}
		}
		if err := s.base.audit(ctx, tx, "api", domain.AuditEnvAttach, "window", windowID,
			fmt.Sprintf("环境记录 in_range=%v", rec.InRange)); err != nil {
			return err
		}
		out = rec
		return nil
	})
	return out, err
}

// decodeReplay 将幂等缓存的 JSON 还原为具体类型。
func decodeReplay[T any](v any) (*T, bool, error) {
	if e, ok := v.(*T); ok {
		return e, false, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false, err
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false, err
	}
	return &out, true, nil
}
