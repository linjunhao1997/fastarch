# sender-service 镜像：跑在 kind 集群里。
# 构建（在 sender-service 目录）：
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/sender-service-linux .
#   docker build -t airepo/fastarch-sender:1 .
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 容器默认 UTC；告警文案、日志、记录时间都按本地时区（MySQL 是 +08:00），
# 不固定时区会出现「告警时间比实际早 8 小时」。
ENV TZ=Asia/Shanghai

COPY bin/sender-service-linux /usr/local/bin/sender-service

EXPOSE 9091 8081

ENTRYPOINT ["sender-service"]
CMD ["grpc", "-c", "/etc/sender/config.yaml"]
