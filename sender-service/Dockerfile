# sender-service 镜像：跑在 kind 集群里。
# 构建（在 sender-service 目录）：
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/sender-service-linux .
#   docker build -t airepo/fastarch-sender:1 .
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

COPY bin/sender-service-linux /usr/local/bin/sender-service

EXPOSE 9091 8081

ENTRYPOINT ["sender-service"]
CMD ["grpc", "-c", "/etc/sender/config.yaml"]
