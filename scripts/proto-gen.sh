#!/usr/bin/env bash
# 统一生成 proto 代码：pb.go / _grpc.pb.go / _http.pb.go
# 用法: bash scripts/proto-gen.sh   （需本机安装 protoc 与 go 插件，见 README）
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
API_DIR="$ROOT/api"
THIRD_PARTY="$ROOT/third_party"

# 缺少生成插件时自动安装
if ! command -v protoc-gen-go >/dev/null 2>&1; then
  echo "install protoc-gen-go ..."
  go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
fi
if ! command -v protoc-gen-go-grpc >/dev/null 2>&1; then
  echo "install protoc-gen-go-grpc ..."
  go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
fi
if ! command -v protoc-gen-go-http >/dev/null 2>&1; then
  echo "install protoc-gen-go-http ..."
  go install github.com/go-kratos/kratos/cmd/protoc-gen-go-http/v2@latest
fi

shopt -s nullglob
proto_files=()
while IFS= read -r -d '' f; do
  proto_files+=("${f#"$ROOT"/}")
done < <(find "$API_DIR" -name '*.proto' -print0)

if [ ${#proto_files[@]} -eq 0 ]; then
  echo "no proto files found under $API_DIR"
  exit 0
fi

cd "$ROOT"
protoc \
  -I . \
  -I "$THIRD_PARTY" \
  --go_out=paths=source_relative:. \
  --go-grpc_out=paths=source_relative:. \
  --go-http_out=paths=source_relative:. \
  "${proto_files[@]}"


# 各服务 internal/conf/conf.proto 只需生成 pb（无 rpc，不走 grpc/http 插件）
conf_files=()
while IFS= read -r -d '' f; do
  conf_files+=("${f#"$ROOT"/}")
done < <(find "$ROOT/app" -path '*/internal/conf/conf.proto' -print0)

for f in "${conf_files[@]}"; do
  protoc -I . --go_out=paths=source_relative:. "$f"
done

echo "conf generation done: ${#conf_files[@]} files"

echo "proto generation done: ${#proto_files[@]} files"
