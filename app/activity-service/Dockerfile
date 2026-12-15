# activity-service 多阶段构建
FROM golang:1.26-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /bin/activity-service ./app/activity-service/cmd

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata && \
    cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime && \
    echo "Asia/Shanghai" > /etc/timezone

WORKDIR /app
COPY --from=builder /bin/activity-service /app/activity-service
COPY app/activity-service/configs /app/configs

ENV APP_ENV=prod
EXPOSE 8100 9100

ENTRYPOINT ["/app/activity-service", "-conf", "/app/configs"]
