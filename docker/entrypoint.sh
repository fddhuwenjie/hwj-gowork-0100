#!/bin/sh
# 服务容器入口脚本：透传参数给服务二进制（-healthcheck 由二进制内置实现）。
set -eu

mkdir -p "$(dirname "${DB_PATH:-/data/bridgemon.db}")"
exec /usr/local/bin/server "$@"
