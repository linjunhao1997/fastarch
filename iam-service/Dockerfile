# iam-service 镜像：跑在 kind 集群里，负责登录态签发与统一判权。
#
# 构建方式：多阶段。编译在 golang 构建镜像里完成，运行镜像只保留二进制，
# 不依赖宿主的 Go 工具链（宿主编译时代码没变、Go 版本却会漂移）。
#
# 构建上下文是**仓库根**：服务用 replace 引用了 ../idl 与 ../contrib，
# 上下文只给服务目录会编译失败。Dockerfile 在服务目录，所以用 -f 指定：
#   docker build -f iam-service/Dockerfile -t airepo/fastarch-iam:1 .
#
# 与 cd 不同的是它**不需要** docker socket —— 它只连 MySQL / Redis。
FROM golang:1.26-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOFLAGS=-trimpath \
    GOPROXY=https://goproxy.cn,direct

# 先只拷依赖清单，go.mod/go.sum 没变时复用模块缓存层。
COPY idl/go.* ./idl/
COPY contrib/go.* ./contrib/
COPY iam-service/go.* ./iam-service/
RUN cd iam-service && go mod download

COPY idl ./idl
COPY contrib ./contrib
COPY iam-service ./iam-service
RUN cd iam-service && go build -ldflags="-s -w" -o /out/iam-service .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 容器默认 UTC；日志/记录时间按本地时区（MySQL 是 +08:00），
# 不固定时区会和 cd/sender 的日志差 8 小时，排查时对不上时间点。
ENV TZ=Asia/Shanghai

COPY --from=build /out/iam-service /usr/local/bin/iam-service

EXPOSE 9090 18081

ENTRYPOINT ["iam-service"]
CMD ["grpc", "-c", "/etc/iam/config.yaml"]
