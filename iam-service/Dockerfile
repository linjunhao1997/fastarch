# iam-service 镜像：跑在 kind 集群里，负责登录态签发与统一判权。
#
# 和 cd-service 一样：二进制在宿主编译（CGO_ENABLED=0 交叉编译），镜像只做搬运。
# 与 cd 不同的是它**不需要** docker socket —— 它只连 MySQL / Redis。
#
# 构建（在 iam-service 目录）：
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/iam-service-linux .
#   docker build -t airepo/fastarch-iam:1 .
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 容器默认 UTC；日志/记录时间按本地时区（MySQL 是 +08:00），
# 不固定时区会和 cd/sender 的日志差 8 小时，排查时对不上时间点。
ENV TZ=Asia/Shanghai

COPY bin/iam-service-linux /usr/local/bin/iam-service

EXPOSE 9090 18081

ENTRYPOINT ["iam-service"]
CMD ["grpc", "-c", "/etc/iam/config.yaml"]
