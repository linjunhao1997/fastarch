# cd-service 镜像：跑在 kind 集群里，负责构建 + 发布。
#
# 为什么二进制在宿主编译、镜像只做「搬运」：
#   1) 本机 Go 工具链与依赖已就绪，容器里重装一遍模块又慢又受网络影响；
#   2) 交叉编译纯 Go 服务（CGO_ENABLED=0）没有任何副作用。
#
# 为什么镜像里要有 docker CLI：
#   kind 节点里只有 containerd，没有 dockerd。构建与「把镜像灌进节点 containerd」
#   都得靠挂进 Pod 的宿主 dockerd socket（/var/run/docker.sock），CLI 是操作入口。
#
# 构建（在 cd-service 目录）：
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/cd-service-linux .
#   docker build -t airepo/fastarch-cd:1 .
FROM alpine:3.20

RUN apk add --no-cache git docker-cli ca-certificates tzdata

# 时区必须是本地时区：cd 把时间格式化成不带时区的字符串回给前端（"2026-12-13 18:17:39"），
# 容器默认 UTC 会让页面上的开始/结束时间整体差 8 小时，而 MySQL 那边是 +08:00。
ENV TZ=Asia/Shanghai

COPY bin/cd-service-linux /usr/local/bin/cd-service

# 源码 checkout 与构建上下文都落在 /work（发布链路里一个 emptyDir）
WORKDIR /work

EXPOSE 8085 9094

ENTRYPOINT ["cd-service"]
CMD ["-c", "/etc/cd/config.yaml"]
