# 青桔单车（qingju-bike）统一命令入口
# 用法示例：
#   make proto        # 生成 proto 代码（pb/grpc/http/conf）
#   make build        # 编译全部服务到 bin/
#   make test         # 运行全部单元测试
#   make run SVC=user-service   # 本地运行单个服务
#   make docker       # 构建全部服务镜像
#   make infra        # 启动本地基础设施（mysql/redis/kafka）

SERVICES := user-service bike-service order-service payment-service location-service operation-service activity-service ai-service
BIN_DIR := bin

.DEFAULT_GOAL := help
.PHONY: proto build test test-race vet fmt lint run docker infra migrate clean help

proto:
	bash scripts/proto-gen.sh

build:
	@mkdir -p $(BIN_DIR)
	@for svc in $(SERVICES); do \
		go build -o $(BIN_DIR)/$$svc ./app/$$svc/cmd || exit 1; \
		echo "built $(BIN_DIR)/$$svc"; \
	done

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

lint:
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not found, fallback to go vet"; \
		go vet ./...; \
	fi

run:
	@if [ -z "$(SVC)" ]; then \
		echo "usage: make run SVC=<service>"; echo "services: $(SERVICES)"; exit 1; \
	fi
	@if echo " $(SERVICES) " | grep -q " $(SVC) "; then \
		go run ./app/$(SVC)/cmd -conf app/$(SVC)/configs; \
	else \
		echo "unknown service '$(SVC)'"; echo "services: $(SERVICES)"; exit 1; \
	fi

docker:
	@for svc in $(SERVICES); do \
		docker build -f app/$$svc/Dockerfile -t qingju/$$svc:dev . || exit 1; \
		echo "built image qingju/$$svc:dev"; \
	done

infra:
	docker compose -f deploy/docker/docker-compose.dev.yaml up -d

migrate:
	@if [ -z "$(SVC)" ]; then \
		echo "usage: make migrate SVC=<service> DIR=up|down|version"; exit 1; \
	fi
	bash scripts/migrate.sh $(SVC) $(or $(DIR),up)

clean:
	rm -rf $(BIN_DIR)

help:
	@echo "targets: proto / build / test / test-race / vet / fmt / lint / run SVC=<service> / docker / infra / migrate SVC=<service> [DIR=up] / clean"
