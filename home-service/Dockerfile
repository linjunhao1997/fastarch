# home-service 镜像：跑在 kind 集群里。
#
# 多阶段构建：编译在 golang 构建镜像里完成，运行镜像只保留二进制。
# 构建上下文是**仓库根**（服务 replace 了 ../idl 与 ../contrib）：
#   docker build -f home-service/Dockerfile -t airepo/fastarch-home:1 .
FROM golang:1.25-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOFLAGS=-trimpath \
    GOPROXY=https://goproxy.cn,direct

COPY idl/go.* ./idl/
COPY contrib/go.* ./contrib/
COPY home-service/go.* ./home-service/
RUN cd home-service && go mod download

COPY idl ./idl
COPY contrib ./contrib
COPY home-service ./home-service
RUN cd home-service && go build -ldflags="-s -w" -o /out/home-service .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata
# 与 cd/sender/iam 一致固定本地时区，否则日志时间是 UTC，和业务数据差 8 小时。
ENV TZ=Asia/Shanghai

COPY --from=build /out/home-service /usr/local/bin/home-service

EXPOSE 9093 8083

ENTRYPOINT ["home-service"]
CMD ["grpc", "-c", "/etc/home/config.yaml"]
