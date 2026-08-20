# 部署说明

## 本地运行

```bash
export GOTOOLCHAIN=local
go build -o bin/server ./cmd/server
PORT=8080 DB_PATH=./data/bridgemon.db ./bin/server
```

数据库文件由服务自动创建并完成 schema 迁移；停止进程后再次以同一 `DB_PATH`
启动即可完成重启恢复（含遗留后台任务恢复）。

## Docker 构建（多架构）

项目日常开发不要求启动 Docker；本机 Go 为 `go1.26.3`，固定评测环境为 `go1.26.5`。
需要严格复现评测环境时，由 buildx 的 `--platform` 决定目标架构：

```bash
# 构建并本地加载 linux/amd64 与 linux/arm64（逐平台）
./build_docker.sh hwj-gowork-0100:local linux/amd64
./build_docker.sh hwj-gowork-0100:local linux/arm64

# 等价手工命令
docker buildx build --platform linux/amd64 -t bridgemon:latest-amd64 --load .
docker buildx build --platform linux/arm64 -t bridgemon:latest-arm64 --load .

# 推送多架构 manifest 到仓库
PUSH=1 IMAGE=myrepo/bridgemon TAG=v1.0.0 ./build_docker.sh
```

构建阶段固定使用 Go toolchain `go1.26.5`（基础镜像摘要见 `.go-annotation-env.json`），
并设置 `GOTOOLCHAIN=local` 禁止自动切换工具链；go.mod 语言版本固定 `go 1.21`。

评测使用与 `Dockerfile` 逐字一致的 `benzhi.Dockerfile`：

```bash
./build_benzhi_docker.sh hwj-gowork-0100-benzhi:amd64 linux/amd64
docker run --rm --network none hwj-gowork-0100-benzhi:amd64 bash
```

## compose 运行

```bash
cp .env.example .env   # 按需修改
docker compose up --build -d
curl http://localhost:8080/healthz
```

compose 引用根目录 Dockerfile 与 `docker/entrypoint.sh` 入口脚本，
数据通过命名卷 `bridgemon-data` 持久化。

## 业务服务容器运行

业务运行镜像由项目 Dockerfile 直接构建后，通过 compose 启动；评测入口镜像用于保留源码和工具链，
不负责启动业务服务。业务本身不依赖任何外部网络服务：

```bash
docker run -d --name bridgemon --network none \
  -v bridgemon-data:/data bridgemon:latest-amd64
docker exec bridgemon /usr/local/bin/server -healthcheck || true
docker logs bridgemon
```

`--network none` 下服务应正常启动、迁移数据库并提供 HTTP 服务（可通过
`docker exec` 或宿主机 exec 验证，因为无端口映射）。亦可省略 `--network none`
并映射端口后直接 curl：

```bash
docker run -d --name bridgemon -p 8080:8080 -v bridgemon-data:/data bridgemon:latest-amd64
curl http://localhost:8080/healthz
curl http://localhost:8080/   # 前端业务页面
```

## 优雅关闭

服务监听 `SIGINT/SIGTERM`：先停止接收新请求并等待在途请求完成
（最长 `SHUTDOWN_TIMEOUT_SECONDS`），随后停止后台任务 worker、关闭数据库。
容器 `docker stop` 默认发送 SIGTERM，可直接触发优雅关闭。
