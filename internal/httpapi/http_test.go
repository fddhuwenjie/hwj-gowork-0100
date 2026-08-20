package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bridgemon/internal/jobs"
	"bridgemon/internal/service"
	"bridgemon/internal/store"
)

// newTestServer 构造内存 HTTP 测试服务器（后端为真实 SQLite 文件）。
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repos := store.NewRepos()
	svcs := service.NewServices(db, repos)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := jobs.NewWorker(db, repos, svcs, time.Hour, 1, logger)
	h := NewHandler(svcs, repos, db, worker, logger)
	router := NewRouter(h, StaticHandler())
	wrapped := RecoverMiddleware(logger)(LoggingMiddleware(logger)(router))
	srv := httptest.NewServer(wrapped)
	t.Cleanup(srv.Close)
	return srv
}

// doJSON 发送 JSON 请求并解析响应。
func doJSON(t *testing.T, method, url string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("响应非 JSON: %s", string(raw))
		}
	}
	return resp.StatusCode, parsed
}

// TestHealthAndFrontend 验证健康检查与前端页面可访问。
func TestHealthAndFrontend(t *testing.T) {
	srv := newTestServer(t)
	code, body := doJSON(t, "GET", srv.URL+"/healthz", nil, nil)
	if code != 200 || body["status"] != "ok" {
		t.Fatalf("healthz 异常: %d %v", code, body)
	}
	// 根路径业务页面
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("根路径应返回 HTML, got %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	html, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(html), "桥梁应变监测数据质量核查") {
		t.Fatal("页面应包含业务标题")
	}
	// 页面引用的 JS 资源
	resp2, err := http.Get(srv.URL + "/static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	js, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != 200 || !strings.Contains(string(js), "/api/v1/queries/risk-gauges") {
		t.Fatalf("app.js 应可访问且引用查询接口, got %d", resp2.StatusCode)
	}
	resp3, err := http.Get(srv.URL + "/static/styles.css")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != 200 {
		t.Fatalf("styles.css 应可访问, got %d", resp3.StatusCode)
	}
}

// TestHTTPDailyFlow 验证 HTTP 层日常作业链路。
func TestHTTPDailyFlow(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	// 创建断面（幂等）
	in := map[string]any{"segment_code": "SEG-H", "segment_name": "HTTP桥", "name": "H1断面"}
	code, sec := doJSON(t, "POST", base+"/api/v1/sections", in, map[string]string{"Idempotency-Key": "h-sec-1"})
	if code != 201 {
		t.Fatalf("创建断面应 201, got %d %v", code, sec)
	}
	code2, sec2 := doJSON(t, "POST", base+"/api/v1/sections", in, map[string]string{"Idempotency-Key": "h-sec-1"})
	if code2 != 200 || sec2["id"] != sec["id"] {
		t.Fatalf("幂等重放应返回相同实体, got %d %v", code2, sec2)
	}
	secID := sec["id"].(string)

	// 非法状态流转 → 422 统一错误
	code, body := doJSON(t, "POST", base+"/api/v1/sections/"+secID+"/transition",
		map[string]any{"next": "SUSPENDED", "version": 1}, nil)
	if code != 422 || body["error"].(map[string]any)["code"] != "INVALID_TRANSITION" {
		t.Fatalf("非法流转应 422, got %d %v", code, body)
	}
	// 版本冲突 → 409
	code, body = doJSON(t, "POST", base+"/api/v1/sections/"+secID+"/transition",
		map[string]any{"next": "ACTIVE", "version": 99}, nil)
	if code != 409 {
		t.Fatalf("版本冲突应 409, got %d %v", code, body)
	}
	// 正常流转
	code, sec = doJSON(t, "POST", base+"/api/v1/sections/"+secID+"/transition",
		map[string]any{"next": "ACTIVE", "version": 1}, nil)
	if code != 200 {
		t.Fatalf("合法流转应 200, got %d %v", code, sec)
	}

	// 采集仪与应变计
	code, col := doJSON(t, "POST", base+"/api/v1/collectors", map[string]any{"code": "HC-1"}, nil)
	if code != 201 {
		t.Fatalf("创建采集仪失败: %v", col)
	}
	colID := col["id"].(string)
	code, gag := doJSON(t, "POST", base+"/api/v1/gauges",
		map[string]any{"section_id": secID, "collector_id": colID, "code": "HG-1"}, nil)
	if code != 201 {
		t.Fatalf("安装应变计失败: %v", gag)
	}
	gagID := gag["id"].(string)

	// R1 规则违反 → 422
	code, body = doJSON(t, "POST", base+"/api/v1/gauges/"+gagID+"/transition",
		map[string]any{"next": "ACTIVE", "version": 1}, nil)
	if code != 422 || body["error"].(map[string]any)["code"] != "RULE_VIOLATION" {
		t.Fatalf("R1 应返回 422 RULE_VIOLATION, got %d %v", code, body)
	}
	// 标定后激活
	code, _ = doJSON(t, "POST", base+"/api/v1/gauges/"+gagID+"/baselines",
		map[string]any{"kind": "INITIAL_ZERO", "zero_value": 1.5, "coeff": 1.0, "operator": "张工"}, nil)
	if code != 201 {
		t.Fatal("标定失败")
	}
	code, gag = doJSON(t, "POST", base+"/api/v1/gauges/"+gagID+"/transition",
		map[string]any{"next": "ACTIVE", "version": 2}, nil)
	if code != 200 {
		t.Fatalf("标定后激活应成功, got %d %v", code, gag)
	}
}

// TestHTTPWindowAndQueries 验证窗口、回传、派生查询与分页参数校验。
func TestHTTPWindowAndQueries(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	_, sec := doJSON(t, "POST", base+"/api/v1/sections",
		map[string]any{"segment_code": "S", "segment_name": "s", "name": "N"}, nil)
	secID := sec["id"].(string)
	doJSON(t, "POST", base+"/api/v1/sections/"+secID+"/transition", map[string]any{"next": "ACTIVE", "version": 1}, nil)
	_, col := doJSON(t, "POST", base+"/api/v1/collectors", map[string]any{"code": "C1", "drift_threshold_ms": 100}, nil)
	colID := col["id"].(string)

	start := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	end := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	code, win := doJSON(t, "POST", base+"/api/v1/windows", map[string]any{
		"section_id": secID, "collector_id": colID,
		"start_at": start, "end_at": end, "expected_count": 1000}, nil)
	if code != 201 {
		t.Fatalf("创建窗口失败: %v", win)
	}
	winID := win["id"].(string)

	// 参数边界：实收超过应收 → 400
	code, body := doJSON(t, "POST", base+"/api/v1/windows/"+winID+"/ingest",
		map[string]any{"received_count": 2000, "drift_ms": 0}, nil)
	if code != 400 {
		t.Fatalf("超量回传应 400, got %d %v", code, body)
	}
	// 正常回传（漂移超限）
	code, win = doJSON(t, "POST", base+"/api/v1/windows/"+winID+"/ingest",
		map[string]any{"received_count": 1000, "drift_ms": 500}, nil)
	if code != 200 {
		t.Fatalf("回传失败: %v", win)
	}
	// 漂移查询
	code, drift := doJSON(t, "GET", base+"/api/v1/queries/drift-segments", nil, nil)
	if code != 200 {
		t.Fatal("漂移查询失败")
	}
	items := drift["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["exceed_count"].(float64) != 1 {
		t.Fatalf("漂移超限应为 1 段, got %v", items)
	}
	// 分页参数非法 → 400
	code, _ = doJSON(t, "GET", base+"/api/v1/windows?sort=badfield", nil, nil)
	if code != 400 {
		t.Fatalf("非法排序应 400, got %d", code)
	}
	// 方法不允许 → 405
	req, _ := http.NewRequest("DELETE", base+"/api/v1/sections/"+secID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 405 {
		t.Fatalf("应返回 405, got %d", resp.StatusCode)
	}
	// 不存在资源 → 404
	code, _ = doJSON(t, "GET", base+"/api/v1/windows/win_none", nil, nil)
	if code != 404 {
		t.Fatalf("应返回 404, got %d", code)
	}
	// 非法 JSON → 400
	resp2, err := http.Post(base+"/api/v1/sections", "application/json", strings.NewReader("{bad"))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != 400 {
		t.Fatalf("非法 JSON 应 400, got %d", resp2.StatusCode)
	}
}

// TestHTTPBatchPartialFailure 验证批量接口部分失败语义。
func TestHTTPBatchPartialFailure(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	_, sec := doJSON(t, "POST", base+"/api/v1/sections",
		map[string]any{"segment_code": "S", "segment_name": "s", "name": "N"}, nil)
	secID := sec["id"].(string)
	doJSON(t, "POST", base+"/api/v1/sections/"+secID+"/transition", map[string]any{"next": "ACTIVE", "version": 1}, nil)
	_, col := doJSON(t, "POST", base+"/api/v1/collectors", map[string]any{"code": "C9"}, nil)
	colID := col["id"].(string)
	start := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	end := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, win := doJSON(t, "POST", base+"/api/v1/windows", map[string]any{
		"section_id": secID, "collector_id": colID,
		"start_at": start, "end_at": end, "expected_count": 100}, nil)
	winID := win["id"].(string)

	code, res := doJSON(t, "POST", base+"/api/v1/batch/windows:ingest", map[string]any{
		"items": []map[string]any{
			{"window_id": winID, "received_count": 95},
			{"window_id": "win_none", "received_count": 10},
		}}, nil)
	if code != 200 {
		t.Fatalf("批量接口应 200, got %d", code)
	}
	if res["succeeded"].(float64) != 1 || res["failed"].(float64) != 1 {
		t.Fatalf("应 1 成功 1 失败, got %v", res)
	}
}

// TestHTTPJobsAndAudit 验证后台任务提交与审计查询。
func TestHTTPJobsAndAudit(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	code, job := doJSON(t, "POST", base+"/api/v1/jobs", map[string]any{
		"type": "DRIFT_SCAN", "payload": map[string]any{"collector_id": "col_x", "drift_ms": 1}}, nil)
	if code != 201 {
		t.Fatalf("提交任务失败: %v", job)
	}
	code, list := doJSON(t, "GET", base+"/api/v1/jobs?status=PENDING", nil, nil)
	if code != 200 || list["total"].(float64) != 1 {
		t.Fatalf("任务列表应有 1 条, got %v", list)
	}
	code, audits := doJSON(t, "GET", base+"/api/v1/audit-records", nil, nil)
	if code != 200 {
		t.Fatal("审计查询失败")
	}
	if _, ok := audits["items"]; !ok {
		t.Fatalf("审计响应应包含 items, got %v", audits)
	}
	// 未知任务类型 → 400
	code, _ = doJSON(t, "POST", base+"/api/v1/jobs", map[string]any{"type": "BOGUS"}, nil)
	if code != 400 {
		t.Fatalf("未知任务类型应 400, got %d", code)
	}
}

// TestHTTPBaselineRejectsZeroCoeff 验证标定误填零系数时端到端报错。
// 修复前：零系数被静默改写为 1.0 并登记成“看似有效”的当前基线，
// 导致后续数据换算失真；修复后必须返回 400 VALIDATION 且不产生基线。
func TestHTTPBaselineRejectsZeroCoeff(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	_, sec := doJSON(t, "POST", base+"/api/v1/sections",
		map[string]any{"segment_code": "S", "segment_name": "s", "name": "N"}, nil)
	secID := sec["id"].(string)
	doJSON(t, "POST", base+"/api/v1/sections/"+secID+"/transition", map[string]any{"next": "ACTIVE", "version": 1}, nil)
	_, col := doJSON(t, "POST", base+"/api/v1/collectors", map[string]any{"code": "C0"}, nil)
	colID := col["id"].(string)
	_, gag := doJSON(t, "POST", base+"/api/v1/gauges",
		map[string]any{"section_id": secID, "collector_id": colID, "code": "HG-0"}, nil)
	gagID := gag["id"].(string)

	// 误填零系数 → 400 VALIDATION，不得产生基线
	code, body := doJSON(t, "POST", base+"/api/v1/gauges/"+gagID+"/baselines",
		map[string]any{"kind": "INITIAL_ZERO", "zero_value": 1.5, "coeff": 0, "operator": "张工"}, nil)
	if code != 400 {
		t.Fatalf("零系数应返回 400, got %d %v", code, body)
	}
	if errCode := body["error"].(map[string]any)["code"]; errCode != "VALIDATION" {
		t.Fatalf("应为 VALIDATION, got %v", errCode)
	}
	_, list := doJSON(t, "GET", base+"/api/v1/gauges/"+gagID+"/baselines", nil, nil)
	if items, ok := list["items"].([]any); ok && len(items) != 0 {
		t.Fatalf("零系数不得产生基线, got %d 条", len(items))
	}

	// 对照：合法正系数仍可 201
	code, _ = doJSON(t, "POST", base+"/api/v1/gauges/"+gagID+"/baselines",
		map[string]any{"kind": "INITIAL_ZERO", "zero_value": 1.5, "coeff": 1.0, "operator": "张工"}, nil)
	if code != 201 {
		t.Fatalf("合法正系数应返回 201, got %d", code)
	}
}
