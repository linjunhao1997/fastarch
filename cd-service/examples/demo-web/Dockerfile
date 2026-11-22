FROM docker.1ms.run/library/nginx:alpine

ARG APP_VERSION=dev
WORKDIR /usr/share/nginx/html
COPY index.html /usr/share/nginx/html/index.html
COPY healthz /usr/share/nginx/html/healthz
COPY version /usr/share/nginx/html/version
RUN sed -i "s/__VERSION__/${APP_VERSION}/g" /usr/share/nginx/html/index.html /usr/share/nginx/html/version

EXPOSE 80
