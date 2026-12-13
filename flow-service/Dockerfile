# flow-service 镜像：跑在 kind 集群里。
# 构建（在 flow-service 目录）：
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/flow-service-linux .
#   docker build -t airepo/fastarch-flow:1 .
#
# 只打包 grpc/http 需要的二进制；mcp 子命令在集群里用不到。
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 与 cd/sender/iam 一致固定本地时区，否则任务/日志时间按 UTC 记，和业务数据差 8 小时。
ENV TZ=Asia/Shanghai

COPY bin/flow-service-linux /usr/local/bin/flow-service

EXPOSE 9092 8082

ENTRYPOINT ["flow-service"]
CMD ["grpc", "-c", "/etc/flow/config.yaml"]
