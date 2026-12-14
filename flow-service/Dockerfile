# flow-service 镜像：跑在 kind 集群里。
#
# 多阶段构建：编译在 golang 构建镜像里完成，运行镜像只保留二进制。
# 构建上下文是**仓库根**（服务 replace 了 ../idl 与 ../contrib）：
#   docker build -f flow-service/Dockerfile -t airepo/fastarch-flow:1 .
#
# 只打包 grpc/http 需要的二进制；mcp 子命令在集群里用不到。
FROM golang:1.25-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOFLAGS=-trimpath \
    GOPROXY=https://goproxy.cn,direct

COPY idl/go.* ./idl/
COPY contrib/go.* ./contrib/
COPY flow-service/go.* ./flow-service/
RUN cd flow-service && go mod download

COPY idl ./idl
COPY contrib ./contrib
COPY flow-service ./flow-service
RUN cd flow-service && go build -ldflags="-s -w" -o /out/flow-service .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 与 cd/sender/iam 一致固定本地时区，否则任务/日志时间按 UTC 记，和业务数据差 8 小时。
ENV TZ=Asia/Shanghai

COPY --from=build /out/flow-service /usr/local/bin/flow-service

EXPOSE 9092 8082

ENTRYPOINT ["flow-service"]
CMD ["grpc", "-c", "/etc/flow/config.yaml"]
