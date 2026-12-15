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

DSN="${QINGJU_MYSQL_DSN:?请设置 QINGJU_MYSQL_DSN，如 mysql://root:root123@tcp(127.0.0.1:3306)/qingju_user}"

migrate -path "$SQL_DIR" -database "$DSN" "$DIRECTION"
