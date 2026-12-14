# cd-service 镜像：跑在 kind 集群里，负责构建 + 发布。
#
# 多阶段构建：编译在 golang 构建镜像里完成，运行镜像只保留二进制 + docker CLI。
# 构建上下文是**仓库根**（服务 replace 了 ../idl 与 ../contrib）：
#   docker build -f cd-service/Dockerfile -t airepo/fastarch-cd:1 .
#
# 为什么镜像里要有 docker CLI：
#   kind 节点里只有 containerd，没有 dockerd。构建与「把镜像灌进节点 containerd」
#   都得靠挂进 Pod 的宿主 dockerd socket（/var/run/docker.sock），CLI 是操作入口。
FROM golang:1.26-alpine AS build

WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOFLAGS=-trimpath \
    GOPROXY=https://goproxy.cn,direct

COPY idl/go.* ./idl/
COPY contrib/go.* ./contrib/
COPY cd-service/go.* ./cd-service/
RUN cd cd-service && go mod download

COPY idl ./idl
COPY contrib ./contrib
COPY cd-service ./cd-service
RUN cd cd-service && go build -ldflags="-s -w" -o /out/cd-service .

FROM alpine:3.20

RUN apk add --no-cache git docker-cli ca-certificates tzdata

# 时区必须是本地时区：cd 把时间格式化成不带时区的字符串回给前端（"2026-12-13 18:17:39"），
# 容器默认 UTC 会让页面上的开始/结束时间整体差 8 小时，而 MySQL 那边是 +08:00。
ENV TZ=Asia/Shanghai

COPY --from=build /out/cd-service /usr/local/bin/cd-service

# 源码 checkout 与构建上下文都落在 /work（发布链路里一个 emptyDir）
WORKDIR /work

EXPOSE 8085 9094

ENTRYPOINT ["cd-service"]
CMD ["-c", "/etc/cd/config.yaml"]
