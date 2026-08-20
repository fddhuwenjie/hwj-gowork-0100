package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"bridgemon/internal/domain"
	"bridgemon/internal/service"
)

// autoCheckPayload 为自动质量核查任务载荷。
type autoCheckPayload struct {
	WindowID    string `json:"window_id"`
	RuleVersion string `json:"rule_version"`
	BatchID     string `json:"batch_id"`
}

// autoQualityCheckHandler 对指定窗口执行自动质量核查。
func autoQualityCheckHandler(svcs *service.Services) Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		var p autoCheckPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("解析自动核查载荷失败: %w", err)
		}
		if p.WindowID == "" {
			return domain.Validation("自动核查载荷缺少 window_id")
		}
		if p.BatchID == "" {
			p.BatchID = "auto-" + domain.FormatTime(domain.NowUTC())[:10]
		}
		_, _, err := svcs.Quality.RunCheck(ctx, service.RunCheckInput{
			BatchID: p.BatchID, RuleVersion: p.RuleVersion,
			TargetType: "window", TargetID: p.WindowID, Actor: "jobs",
		}, "job-auto-check-"+p.WindowID+"-"+p.BatchID)
		return err
	}
}

// driftScanPayload 为漂移扫描任务载荷。
type driftScanPayload struct {
	CollectorID string `json:"collector_id"`
	DriftMs     int64  `json:"drift_ms"`
}

// driftScanHandler 对指定采集仪执行漂移扫描并生成异常。
func driftScanHandler(svcs *service.Services) Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		var p driftScanPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("解析漂移扫描载荷失败: %w", err)
		}
		if p.CollectorID == "" {
			return domain.Validation("漂移扫描载荷缺少 collector_id")
		}
		_, err := svcs.Daily.ReportDrift(ctx, p.CollectorID, service.ReportDriftInput{
			DriftMs: p.DriftMs, Actor: "jobs",
		})
		return err
	}
}

// missingScanPayload 为缺失扫描任务载荷。
type missingScanPayload struct {
	WindowID      string `json:"window_id"`
	ReceivedCount int64  `json:"received_count"`
	DriftMs       int64  `json:"drift_ms"`
	RuleVersion   string `json:"rule_version"`
}

// missingScanHandler 对窗口执行缺失扫描（等价于一次数据回传核查）。
func missingScanHandler(svcs *service.Services) Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		var p missingScanPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("解析缺失扫描载荷失败: %w", err)
		}
		if p.WindowID == "" {
			return domain.Validation("缺失扫描载荷缺少 window_id")
		}
		_, _, err := svcs.Daily.IngestWindow(ctx, p.WindowID, service.IngestInput{
			ReceivedCount: p.ReceivedCount, DriftMs: p.DriftMs, RuleVersion: p.RuleVersion,
		}, "job-missing-scan-"+p.WindowID)
		return err
	}
}
