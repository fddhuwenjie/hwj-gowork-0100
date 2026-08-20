# HTTP API 说明

统一约定：

- 请求与响应均为 JSON；创建类端点支持 `Idempotency-Key` 请求头实现幂等提交。
- 更新/流转类端点要求携带实体的当前 `version`，版本不匹配返回 `409 CONFLICT`。
- 错误响应统一为 `{"error": {"code": "...", "message": "..."}}`。
- 列表端点支持 `page`、`page_size`、`sort`、`order(asc|desc)` 与字段等值过滤
  （如 `?status=OPEN`）；排序字段有白名单，非法字段返回 400。
- `X-Actor` 请求头用于审计记录操作人，缺省为 `api`。

错误码与 HTTP 状态映射：

| code | HTTP | 含义 |
| --- | --- | --- |
| `VALIDATION` | 400 | 参数校验失败 |
| `NOT_FOUND` | 404 | 资源不存在 |
| `CONFLICT` | 409 | 版本冲突/唯一性冲突 |
| `INVALID_TRANSITION` | 422 | 非法状态流转 |
| `RULE_VIOLATION` | 422 | 违反业务规则（R1-R10） |
| `METHOD_NOT_ALLOWED` | 405 | 方法不允许 |
| `INTERNAL` | 500 | 服务内部错误 |

## 端点清单

### 健康与元信息

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活检查（含数据库连通性） |
| GET | `/api/v1/rule-versions` | 可用核查规则版本（v1.0 / v2.0） |

### 断面与区段

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/sections` | 布设断面（幂等） |
| GET | `/api/v1/sections` | 断面分页列表 |
| GET | `/api/v1/sections/{id}` | 断面详情 |
| POST | `/api/v1/sections/{id}/transition` | 断面状态流转 `{next, version}` |
| GET | `/api/v1/sections/{id}/overview` | 断面总览（派生查询） |
| GET | `/api/v1/segments` | 区段断面统计（派生查询） |

### 采集仪

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/collectors` | 注册采集仪（幂等） |
| GET | `/api/v1/collectors` | 采集仪分页列表 |
| GET | `/api/v1/collectors/{id}` | 采集仪详情 |
| POST | `/api/v1/collectors/{id}/drift` | 上报时钟漂移 `{drift_ms}`（UC4：超阈值级联异常+维护任务） |
| POST | `/api/v1/collectors/{id}/status` | 状态变更 `{status, version}`（OFFLINE 停用为终态，不可恢复） |
| GET | `/api/v1/collectors/{id}/drift-segments` | 单台采集仪漂移超限数据段数量 |

### 应变计与基线

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/gauges` | 安装应变计（幂等；R9 断面须 ACTIVE） |
| GET | `/api/v1/gauges` | 应变计分页列表 |
| GET | `/api/v1/gauges/{id}` | 应变计详情 |
| POST | `/api/v1/gauges/{id}/transition` | 状态流转 `{next, version}`（R1 零点标定前置；退役级联取消任务） |
| POST | `/api/v1/gauges/{id}/baselines` | 登记基线版本（R8 版本递增；UC5 事务） |
| GET | `/api/v1/gauges/{id}/baselines` | 应变计基线版本列表 |
| GET | `/api/v1/baselines` | 基线分页列表 |

### 采样窗口、回传与环境

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/windows` | 创建采样窗口（幂等；R9 断面须 ACTIVE、采集仪须运行、R10 复测时序校验） |
| GET | `/api/v1/windows` | 窗口分页列表 |
| GET | `/api/v1/windows/{id}` | 窗口详情 |
| POST | `/api/v1/windows/{id}/ingest` | 数据回传（幂等；UC1：缺失率超阈值级联缺测区间/复测任务/异常） |
| POST | `/api/v1/windows/{id}/env` | 关联环境参数（R3 超范围标记+环境异常） |
| GET | `/api/v1/env-records` | 环境记录分页列表 |

### 缺测区间与异常

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/missing-intervals` | 缺测区间分页列表 |
| POST | `/api/v1/missing-intervals/{id}/waive` | 豁免缺测区间 `{version, reason}` |
| POST | `/api/v1/anomalies` | 人工登记异常（幂等） |
| GET | `/api/v1/anomalies` | 异常分页列表 |
| GET | `/api/v1/anomalies/{id}` | 异常详情 |
| POST | `/api/v1/anomalies/{id}/transition` | 异常流转 `{next, version}`（UC2：闭环前置校验） |

### 批量操作（部分失败）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/batch/windows:ingest` | 批量回传 `{items:[{window_id, received_count, drift_ms}]}` |
| POST | `/api/v1/batch/anomalies:acknowledge` | 批量确认 `{ids:[...]}` |

响应格式：`{"total": n, "succeeded": n, "failed": n, "items": [{"...", "ok": true, "error": "..."}]}`，
每条独立事务，部分失败不影响其他条目。

### 任务

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/tasks` | 任务分页列表（type=RETEST/MAINTENANCE/REVIEW） |
| POST | `/api/v1/tasks/{id}/assign` | 派单 `{version, assignee}` |
| POST | `/api/v1/tasks/{id}/start` | 开始 `{version}` |
| POST | `/api/v1/tasks/{id}/complete` | 完成 `{version, note}`（复测任务联动关闭缺测区间 R7/R10） |
| POST | `/api/v1/tasks/{id}/verify` | 核验 `{version}` |
| POST | `/api/v1/tasks/{id}/cancel` | 取消 `{version, note}` |

### 质量核查与复核归档

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/quality-checks` | 执行核查 `{batch_id, rule_version, target_type, target_id}`（幂等；R4 校验） |
| GET | `/api/v1/quality-checks` | 核查分页列表 |
| GET | `/api/v1/quality-checks/{id}` | 核查详情 |
| POST | `/api/v1/quality-checks/{id}/reviews` | 提交复核结论（UC3 事务） |
| POST | `/api/v1/quality-checks/{id}/archive` | 归档 `{version}`（R5 异常闭环前置） |
| GET | `/api/v1/quality-batches` | 执行批次汇总（派生查询） |

### 派生查询

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/queries/risk-gauges?days=7&rule_version=v2.0` | 近 N 天缺失率超阈值且未复测的应变计及关联断面（缺失率降序、编码升序） |
| GET | `/api/v1/queries/drift-segments` | 各采集仪漂移超限数据段数量（超限数降序、编码升序） |

### 后台任务与审计

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/jobs` | 提交后台任务 `{type, payload, max_attempts}` |
| GET | `/api/v1/jobs` | 后台任务分页列表 |
| GET | `/api/v1/audit-records` | 审计记录分页列表 |

后台任务类型：`AUTO_QUALITY_CHECK`（载荷 `{window_id, rule_version?, batch_id?}`）、
`DRIFT_SCAN`（`{collector_id, drift_ms}`）、`MISSING_SCAN`（`{window_id, received_count, drift_ms?}`）。

## 典型调用序列

```bash
# 1. 布设断面并启用
curl -X POST $BASE/api/v1/sections -d '{"segment_code":"SEG-A","segment_name":"主桥","name":"S1"}'
curl -X POST $BASE/api/v1/sections/$SEC/transition -d '{"next":"ACTIVE","version":1}'

# 2. 注册采集仪、安装应变计、零点标定、进入在测
curl -X POST $BASE/api/v1/collectors -d '{"code":"C1","drift_threshold_ms":500}'
curl -X POST $BASE/api/v1/gauges -d '{"section_id":"'$SEC'","collector_id":"'$COL'","code":"G1"}'
curl -X POST $BASE/api/v1/gauges/$GAG/baselines -d '{"kind":"INITIAL_ZERO","zero_value":1000,"coeff":1.0,"operator":"张工"}'
curl -X POST $BASE/api/v1/gauges/$GAG/transition -d '{"next":"ACTIVE","version":2}'

# 3. 创建窗口并回传（缺失率超阈值将级联生成缺测区间与复测任务）
curl -X POST $BASE/api/v1/windows -d '{"section_id":"'$SEC'","collector_id":"'$COL'","start_at":"...","end_at":"...","expected_count":1000}'
curl -X POST $BASE/api/v1/windows/$WIN/ingest -H 'Idempotency-Key: k-1' -d '{"received_count":900,"drift_ms":100}'

# 4. 查询风险应变计与漂移统计
curl "$BASE/api/v1/queries/risk-gauges?days=7"
curl "$BASE/api/v1/queries/drift-segments"
```
