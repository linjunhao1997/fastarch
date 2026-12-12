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

COPY bin/cd-service-linux /usr/local/bin/cd-service

# 源码 checkout 与构建上下文都落在 /work（发布链路里一个 emptyDir）
WORKDIR /work

EXPOSE 8085 9094

ENTRYPOINT ["cd-service"]
CMD ["-c", "/etc/cd/config.yaml"]
