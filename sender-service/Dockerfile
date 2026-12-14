# sender-service 镜像：跑在 kind 集群里。
#
# 多阶段构建：编译在 golang 构建镜像里完成，运行镜像只保留二进制。
# 构建上下文是**仓库根**（服务 replace 了 ../idl 与 ../contrib）：
#   docker build -f sender-service/Dockerfile -t airepo/fastarch-sender:1 .
FROM golang:1.25-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOFLAGS=-trimpath \
    GOPROXY=https://goproxy.cn,direct

COPY idl/go.* ./idl/
COPY contrib/go.* ./contrib/
COPY sender-service/go.* ./sender-service/
RUN cd sender-service && go mod download

COPY idl ./idl
COPY contrib ./contrib
COPY sender-service ./sender-service
RUN cd sender-service && go build -ldflags="-s -w" -o /out/sender-service .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 容器默认 UTC；告警文案、日志、记录时间都按本地时区（MySQL 是 +08:00），
# 不固定时区会出现「告警时间比实际早 8 小时」。
ENV TZ=Asia/Shanghai

COPY --from=build /out/sender-service /usr/local/bin/sender-service

EXPOSE 9091 8081

ENTRYPOINT ["sender-service"]
CMD ["grpc", "-c", "/etc/sender/config.yaml"]
