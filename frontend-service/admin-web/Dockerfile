# 控制台镜像：多阶段，vite 构建在容器里完成，只有静态产物进运行镜像。
#
# 构建上下文是**仓库根**（构建要拿到 admin-web 目录）：
#   docker build -f frontend-service/admin-web/Dockerfile -t airepo/fastarch-console:1 .
#
# npm 走 npmmirror：容器里没有宿主那套内网 npm 配置，直连官方源在国内会超时。
FROM node:22-alpine AS build

WORKDIR /app
ENV NPM_CONFIG_REGISTRY=https://registry.npmmirror.com

# 先只拷依赖清单，package-lock.json 没变时复用 node_modules 层。
COPY frontend-service/admin-web/package*.json ./
RUN npm ci

COPY frontend-service/admin-web/ ./
RUN npm run build

FROM nginx:alpine

COPY frontend-service/admin-web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 80
