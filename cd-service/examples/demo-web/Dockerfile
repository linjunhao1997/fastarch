# demo-web 示例镜像：静态站点，用来演示「构建 → 部署 → 验证 → 回滚」。
#
# 构建上下文是**仓库根**（cd 的构建阶段固定以仓库根为上下文，
# 这样用 replace 引用 ../idl、../contrib 的服务也能编译），
# 所以这里的 COPY 路径要相对仓库根写；Dockerfile 本身仍在示例目录：
#   docker build -f cd-service/examples/demo-web/Dockerfile -t fastcd/demo-web:1 .
FROM docker.1ms.run/library/nginx:alpine

ARG APP_VERSION=dev
WORKDIR /usr/share/nginx/html
COPY cd-service/examples/demo-web/index.html /usr/share/nginx/html/index.html
COPY cd-service/examples/demo-web/healthz /usr/share/nginx/html/healthz
COPY cd-service/examples/demo-web/version /usr/share/nginx/html/version
RUN sed -i "s/__VERSION__/${APP_VERSION}/g" /usr/share/nginx/html/index.html /usr/share/nginx/html/version

EXPOSE 80
