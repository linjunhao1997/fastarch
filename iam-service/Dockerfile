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

COPY bin/iam-service-linux /usr/local/bin/iam-service

EXPOSE 9090 18081

ENTRYPOINT ["iam-service"]
CMD ["grpc", "-c", "/etc/iam/config.yaml"]
