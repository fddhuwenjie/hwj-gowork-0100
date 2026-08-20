# 架构设计

## 分层职责

| 层 | 目录 | 职责 |
| --- | --- | --- |
| HTTP 层 | `internal/httpapi` | 自研轻量路由器（go 1.21 兼容）、参数解析、统一 JSON 错误、中间件（日志/恢复）、静态资源托管、优雅关闭 |
| 服务层 | `internal/service` | 三条业务流程编排、跨实体规则校验、事务边界、幂等提交 |
| 领域层 | `internal/domain` | 12 个实体、状态机与合法流转表、R1-R10 规则、规则版本 |
| 持久层 | `internal/store` | SQLite schema 迁移、13 个仓储、乐观锁、分页过滤排序、派生查询 |

依赖方向：httpapi → service → domain；service → store；domain 不依赖任何外层。

## 持久化实体（12 张业务表）

1. `monitoring_sections` 监测断面（含桥梁区段 segment_code/segment_name）
2. `strain_gauges` 应变计（含校准状态与当前基线）
3. `data_collectors` 数据采集仪（含漂移阈值）
4. `sampling_windows` 采样窗口（含回传统计、缺失率、漂移、环境标记）
5. `env_records` 环境参数记录
6. `baselines` 零点基线版本（含校准系数）
7. `missing_intervals` 缺测区间
8. `anomaly_events` 异常事件
9. `tasks` 任务（复测/维护/人工复核统一模型）
10. `quality_checks` 质量核查记录（含规则版本 rule_version 与执行批次 batch_id）
11. `jobs` 后台任务（持久化重试）
12. `audit_records` 审计记录（兼作幂等键存储）

## 状态机

| 实体 | 状态数 | 合法流转 |
| --- | --- | --- |
| 断面 | 4 | PLANNED→ACTIVE→SUSPENDED→ACTIVE；→RETIRED（终态） |
| 采集仪 | 3 | ACTIVE↔MAINTENANCE；→OFFLINE（终态）；仅 ACTIVE 可承接采样窗口 |
| 应变计 | 5 | PENDING→INSTALLED→ACTIVE→SUSPENDED；→RETIRED；INSTALLED→ACTIVE 需 R1 |
| 采样窗口 | 4 | OPEN→COMPLETE/INCOMPLETE→CHECKED；INCOMPLETE→COMPLETE（复测补齐） |
| 缺测区间 | 4 | OPEN→RETESTING→RESOLVED；OPEN→WAIVED |
| 异常事件 | 5 | OPEN→ACKNOWLEDGED→PROCESSING→RESOLVED→CLOSED；RESOLVED→PROCESSING |
| 任务 | 6 | OPEN→ASSIGNED→IN_PROGRESS→DONE→VERIFIED；前段可 CANCELLED |
| 质量核查（主流程） | 6 | PENDING→EVALUATING→FLAGGED→REVIEWING→CONFIRMED→ARCHIVED；EVALUATING→CONFIRMED；REVIEWING→FLAGGED 回退 |
| 后台任务 | 5 | PENDING→RUNNING→SUCCEEDED/FAILED→PENDING(重试)/DEAD |

所有流转由领域层 `Transition` 校验，非法转换返回 `INVALID_TRANSITION`（HTTP 422）。

## 三条相互制约的流程

1. **日常作业**：断面布设→启用→采集仪注册→应变计安装→零点标定→在测→创建窗口→
   数据回传→环境关联。回传缺失率超阈值时级联生成缺测区间、复测任务与缺失异常。
2. **异常处置**：异常确认→处置（维护任务）→解决→闭环。未闭环异常阻断评估（R4）与归档（R5）。
3. **复核归档**：质量核查（批次+规则版本）→疑点标记→复核任务→人工结论→确认→归档。
   归档要求关联异常全部闭环（R5）。

## 事务性多实体用例

| 用例 | 涉及实体 |
| --- | --- |
| UC1 数据回传 | 窗口 + 缺测区间 + 复测任务 + 异常 + 审计 |
| UC2 异常闭环 | 异常 + 任务校验 + 审计 |
| UC3 复核提交 | 核查记录 + 复核任务校验/重建 + 审计 |
| UC4 漂移上报 | 采集仪 + 异常 + 维护任务 + 审计 |
| UC5 零点标定 | 基线 + 应变计（当前基线/标定标志）+ 审计 |

任一失败整体回滚（`store.WithTx`）。

## 幂等、并发与恢复

- 幂等：`Idempotency-Key` 头；首次执行结果快照持久化于审计存储，重复请求返回快照。
- 乐观锁：更新携带 `version`，`UPDATE ... WHERE id=? AND version=?`，冲突返回 409。
- 并发：SQLite 单连接串行化 + busy_timeout；批量接口每条独立事务，部分失败互不影响。
- 恢复：进程重启后 schema 幂等迁移；遗留 RUNNING 任务重置为 PENDING 继续执行。

## 派生查询（稳定排序）

- 近 N 天缺失率超阈值且未复测的应变计 + 关联断面：`ORDER BY missing_rate DESC, gauge_code ASC`
- 各采集仪漂移超限数据段数量：`ORDER BY exceed_count DESC, code ASC`
- 执行批次汇总：按 batch_id 聚合；区段断面统计：按 segment_code 聚合
- 断面总览：断面 + 应变计健康 + 最近窗口 + 未决事项
