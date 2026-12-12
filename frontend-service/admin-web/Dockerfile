# 控制台镜像：直接托管已构建的 dist，不再跑 vite dev server。
#
# 构建（在 admin-web 目录）：
#   npm ci && npm run build            # 产物在 dist/
#   docker build -t airepo/fastarch-console:1 .
#
# 之所以把构建放在宿主机而不是镜像里的多阶段构建：本机 npm 走的是已有依赖与
# 内网镜像，容器里重装 node_modules 又慢又容易受网络影响；镜像只负责托管产物。
FROM nginx:alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY dist/ /usr/share/nginx/html/

EXPOSE 80
