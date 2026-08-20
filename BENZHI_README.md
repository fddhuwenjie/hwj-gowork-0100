# 本质评测环境说明

## 项目

- 项目编号：`hwj-gowork-0100`
- 项目名称：桥梁应变监测数据质量核查服务
- 项目说明：基于 Go HTTP JSON 和 SQLite 文件持久化的桥梁应变监测数据质量核查服务

## 固定环境

- Go toolchain：`go1.26.5`
- go.mod language version：`go 1.21`
- GOTOOLCHAIN：`local`
- 支持平台：`linux/amd64`、`linux/arm64`
- Docker 基础镜像：`golang:1.26.5-bookworm`
- Docker manifest：`golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd`

## 构建与运行

`benzhi.Dockerfile` 与项目 `Dockerfile` 逐字一致，评测脚本只切换 Dockerfile 名称。镜像保留完整源码和 Go 工具链，构建阶段只执行 `go build ./...`。

```bash
BUILDER=desktop-linux ./build_benzhi_docker.sh hwj-gowork-0100-benzhi:amd64 linux/amd64
BUILDER=desktop-linux ./build_benzhi_docker.sh hwj-gowork-0100-benzhi:arm64 linux/arm64
docker run --rm --platform linux/amd64 --network none hwj-gowork-0100-benzhi:amd64 bash
```

容器内验证：

```bash
go version
go env GOTOOLCHAIN GOPROXY GOSUMDB GOMODCACHE GOCACHE
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
```

本机 Go 版本与固定容器工具链不一致时，以容器结果作为环境一致性证明；本项目不依赖外部服务，日常本机开发可直接执行项目 README 中的 Go 命令。
