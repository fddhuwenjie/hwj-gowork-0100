# 桥梁应变监测数据质量核查服务

一个基于 Go 标准库 `net/http` 与 `database/sql` + SQLite（真实文件持久化）的业务服务，
覆盖桥梁应变监测数据的**日常作业、异常处置、复核归档**三条相互制约的业务流程。

## 功能概览

- 管理对象：应变计、监测断面（含桥梁区段）、数据采集仪、环境参数记录、质量核查记录
- 统一业务模型：桥梁区段、采样窗口、零点基线版本、仪器校准（基线系数）、缺测区间、
  异常事件、人工复核、维护任务、规则版本、执行批次、审计记录、后台任务
- 核心业务规则：
  - R1 应变计初始零点必须标定后方可进入在测状态
  - R2 数据缺失率超过阈值必须复测（自动生成缺测区间与复测任务）
  - R3 环境参数超范围数据必须标记（窗口 `env_flag` + 环境异常）
  - R4 未闭环异常所属应变计禁止纳入评估
  - R5 归档要求关联异常全部闭环且复核任务完结
  - R6 采集仪时钟漂移超阈值的数据段单独统计与查询
  - R7 缺测区间仅当复测任务完成后方可关闭
  - R8 基线版本号唯一递增，新基线自动成为当前基线
  - R9 断面非 ACTIVE 时禁止安装应变计/创建窗口
  - R10 复测窗口开始时间必须晚于原窗口结束时间
- 通用能力：幂等提交（`Idempotency-Key`）、乐观锁版本冲突（409）、批量操作部分失败、
  可持久化后台任务指数退避重试、审计追踪、分页/过滤/稳定排序

## 快速开始

前置条件：Go ≥ 1.21（开发机），或 Docker（容器运行）。

```bash
# 本地运行（默认端口 8080，数据库文件 ./data/bridgemon.db）
go run ./cmd/server

# 指定配置
PORT=8080 DB_PATH=./data/bridgemon.db go run ./cmd/server

# 健康检查
curl http://localhost:8080/healthz

# 打开前端页面
open http://localhost:8080/
```

核心能力完全离线可用，无任何外部网络服务依赖。

## 配置项（环境变量）

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `PORT` | `8080` | HTTP 监听端口 |
| `DB_PATH` | `./data/bridgemon.db` | SQLite 数据库文件路径 |
| `LOG_LEVEL` | `info` | 结构化日志级别（debug/info/warn/error） |
| `SHUTDOWN_TIMEOUT_SECONDS` | `10` | 优雅关闭最长等待 |
| `JOB_POLL_INTERVAL_MS` | `500` | 后台任务轮询间隔 |
| `JOB_WORKER_COUNT` | `2` | 后台任务并发 worker 数 |

## 固定评测文件与 Docker

仓库已固定加入 `benzhi.Dockerfile`、`build_benzhi_docker.sh`、`BENZHI_README.md` 和
`.go-annotation-env.json`。`benzhi.Dockerfile` 与 `Dockerfile` 逐字一致，均锁定
Go `1.26.5` 的官方多架构镜像摘要，构建阶段只执行 `go build ./...`，不会启动业务容器。

本机当前 Go 为 `go1.26.3`，与固定评测工具链 `go1.26.5` 不一致。因此本机可以直接运行
测试和静态检查，但需要容器时应使用固定脚本；若只做日常开发，不需要启动 Docker。

```bash
# 本机开发验证
GOTOOLCHAIN=local go test ./... -count=1

# 固定评测入口，按目标平台逐个平台构建
BUILDER=desktop-linux ./build_benzhi_docker.sh hwj-gowork-0100-benzhi:amd64 linux/amd64
BUILDER=desktop-linux ./build_benzhi_docker.sh hwj-gowork-0100-benzhi:arm64 linux/arm64
docker run --rm --network none hwj-gowork-0100-benzhi:amd64 bash

# 业务服务使用 compose 运行；数据由命名卷持久化
cp .env.example .env
docker compose up --build
```

评测文件的完整说明和固定环境字段见 [BENZHI_README.md](BENZHI_README.md)。

## 验证命令

```bash
export GOTOOLCHAIN=local
go build ./...
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
```

测试覆盖：领域状态机与非法流转、服务三条流程、SQLite 仓储（分页/排序/乐观锁）、
HTTP Handler（统一错误/幂等/边界）、事务回滚、并发竞态、数据库关闭后重开恢复。

## 项目结构

```
cmd/server/        服务入口（读取 PORT/DB_PATH，组装依赖，优雅关闭）
internal/config/   环境变量配置
internal/domain/   12 个实体、状态机、R1-R10 跨实体规则、规则版本
internal/store/    SQLite schema 迁移与 13 个仓储（事务、派生查询）
internal/service/  日常作业/异常处置/复核归档/任务/查询/总览服务
internal/jobs/     可持久化后台任务执行器（退避重试、重启恢复）
internal/httpapi/  自研路由器、45 个端点、中间件、统一 JSON 错误
web/               前端静态资源（embed 托管，根路径直接展示）
docs/              架构、接口与部署文档
docker/            入口脚本
```

## API 摘要

详见 [docs/api.md](docs/api.md)。核心端点：

- `POST /api/v1/sections` 布设断面；`POST /api/v1/sections/{id}/transition` 状态流转
- `POST /api/v1/gauges` 安装应变计；`POST /api/v1/gauges/{id}/baselines` 零点标定
- `POST /api/v1/windows/{id}/ingest` 数据回传（幂等，级联缺测/复测/异常）
- `POST /api/v1/quality-checks` 执行核查；`POST /api/v1/quality-checks/{id}/reviews` 人工复核
- `GET /api/v1/queries/risk-gauges?days=7` 近 7 天缺失率超阈值且未复测的应变计与断面
- `GET /api/v1/queries/drift-segments` 各采集仪时钟漂移超限数据段数量

## 文档索引

- [docs/architecture.md](docs/architecture.md)：分层、实体、状态机与规则
- [docs/api.md](docs/api.md)：HTTP 接口说明
- [docs/deployment.md](docs/deployment.md)：构建与部署说明
