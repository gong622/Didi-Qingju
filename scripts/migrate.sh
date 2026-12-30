#!/usr/bin/env bash
# 数据库迁移执行脚本（基于 golang-migrate）
# 用法: bash scripts/migrate.sh <service> [up|down|version]
# 示例: bash scripts/migrate.sh user up
set -euo pipefail

SERVICE="${1:?用法: migrate.sh <service> [up|down|version]}"
DIRECTION="${2:-up}"
SQL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/deploy/sql/$SERVICE"

if [ ! -d "$SQL_DIR" ]; then
  echo "no migration dir for service '$SERVICE' ($SQL_DIR)"
  exit 1
fi

if ! command -v migrate >/dev/null 2>&1; then
  echo "golang-migrate not found. install first:"
  echo "  go install -tags 'mysql' github.com/golang-migrate/migrate/v4/cmd/migrate@latest"
  exit 1
fi

# DSN：显式设置 QINGJU_MYSQL_DSN 优先；未设置时按本地开发惯例拼默认值
# （root:root123@tcp(127.0.0.1:3306)/qingju_<user>，库名取服务名去掉 -service 后缀）
if [ -z "${QINGJU_MYSQL_DSN:-}" ]; then
  DB_NAME="${SERVICE%-service}"
  QINGJU_MYSQL_DSN="mysql://root:root123@tcp(127.0.0.1:3306)/qingju_${DB_NAME}"
  echo "QINGJU_MYSQL_DSN not set, using default: $QINGJU_MYSQL_DSN"
fi

# down 方向二次确认（CI / 非交互场景设 MIGRATE_CONFIRM_DOWN=1 跳过）
# golang-migrate 自身也会对 down 弹出 [y/N] 确认，故统一以管道喂入 y
if [ "$DIRECTION" = "down" ]; then
  if [ "${MIGRATE_CONFIRM_DOWN:-0}" != "1" ] && [ -t 0 ]; then
    read -r -p "即将对 $SERVICE 执行 DOWN 迁移（可能删表），确认？输入 yes 继续: " answer
    if [ "$answer" != "yes" ]; then
      echo "aborted"
      exit 1
    fi
  fi
  printf 'y\n' | migrate -path "$SQL_DIR" -database "$QINGJU_MYSQL_DSN" down
else
  migrate -path "$SQL_DIR" -database "$QINGJU_MYSQL_DSN" "$DIRECTION"
fi
