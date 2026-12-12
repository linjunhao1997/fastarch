# home-service 镜像：跑在 kind 集群里。
# 构建（在 home-service 目录）：
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/home-service-linux .
#   docker build -t airepo/fastarch-home:1 .
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

COPY bin/home-service-linux /usr/local/bin/home-service

EXPOSE 9093 8083

ENTRYPOINT ["home-service"]
CMD ["grpc", "-c", "/etc/home/config.yaml"]
