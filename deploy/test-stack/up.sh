#!/bin/sh
# 起一套 fastarch-test 测试栈：独立命名空间 + 独立 *_test 库，不动平台栈。
#
# 前置（只做一次）：
#   - MySQL 里已有 cd_test / fastarch_test / flow_test / home_test / sender_test
#     （复制方法见 deploy/test-stack/README.md）
#   - kind 集群可访问，kubectl 用 kind-dev context
#
# 用法：
#   sh deploy/test-stack/up.sh            # 部署/更新
#   sh deploy/test-stack/up.sh --delete   # 拆掉整栈
set -e

NS=fastarch-test
APP_NS=fastarch-tdev
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DEPLOY="$ROOT/deploy"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

if [ "$1" = "--delete" ]; then
  kubectl delete namespace "$NS" --ignore-not-found
  kubectl delete namespace "$APP_NS" --ignore-not-found
  exit 0
fi

# 1) 命名空间：平台副本 + cd 发布用的测试环境命名空间（fastarch- + 环境 code）
kubectl get namespace "$NS" >/dev/null 2>&1 || kubectl create namespace "$NS"
kubectl get namespace "$APP_NS" >/dev/null 2>&1 || kubectl create namespace "$APP_NS"

# 2) 复用平台栈的 Secret（DB 口令、Harbor robot、JWT 密钥等）
#    去掉 resourceVersion/uid 等元数据，否则 apply 会因版本冲突失败
for s in iam-secrets cd-secrets; do
  kubectl -n fastarch-platform get secret "$s" -o json \
    | python3 -c '
import json, sys
obj = json.load(sys.stdin)
meta = obj["metadata"]
for k in ("resourceVersion", "uid", "creationTimestamp", "managedFields", "namespace", "annotations"):
    meta.pop(k, None)
meta["namespace"] = sys.argv[1]
json.dump(obj, sys.stdout)
' "$NS" \
    | kubectl -n "$NS" apply -f - >/dev/null
done

# 3) 统一改写：命名空间、库名、IAM 地址
rewrite() {
  sed -e "s/namespace: fastarch-platform/namespace: $NS/" \
      -e "s/fastarch_dev/fastarch_test/g" \
      -e "s/cd_dev/cd_test/g" \
      -e "s/sender_dev/sender_test/g" \
      -e "s/flow_dev/flow_test/g" \
      -e "s/home_dev/home_test/g" \
      -e "s/iam\.fastarch-platform\.svc\.cluster\.local/iam.$NS.svc.cluster.local/g" \
      "$1"
}

# 去掉集群级对象与 Ingress：
#   - ClusterRole 共用平台栈那份；ClusterRoleBinding 同名会抢走平台 cd 的权限，
#     测试栈另建 fastarch-cd-test 绑到本命名空间的 SA。
#   - Ingress 的 host 会和平台栈冲突（admission webhook 直接拒绝）。
strip_cluster_scope() {
  python3 -c '
import sys
docs = open(sys.argv[1], encoding="utf-8").read().split("\n---\n")
keep = [d for d in docs if "kind: Ingress" not in d
        and "kind: ClusterRole\n" not in d
        and "kind: ClusterRoleBinding" not in d]
print("\n---\n".join(keep))
' "$1"
}

rewrite "$DEPLOY/iam-config.yaml" > "$TMP/iam-config.yaml"
# 控制台对外是 8090 端口转发（没有 Ingress），详情链接直接用本机 IP，别用 fastarch-test.local
CONSOLE_URL="http://${HOST_IP:-$(hostname -I | awk '{print $1}')}:${CONSOLE_PORT:-8090}"
# cd 的入口域名换掉，避免测试栈发布出来的 Ingress 和 dev 抢同一个 host；
# 同时补上 console_url（详情链接点得开）和 on_success: all（成功也发卡，便于当场验证通知）
rewrite "$DEPLOY/cd-config.yaml" \
  | sed -e 's/ingress_domain: "fastarch.local"/ingress_domain: "fastarch-test.local"/' \
        -e "s|console_url: \"\"|console_url: \"$CONSOLE_URL\"|" \
        -e 's|on_success: ""|on_success: "all"|' > "$TMP/cd-config.yaml"
for f in iam-app cd-app sender-app flow-app home-app; do
  rewrite "$DEPLOY/$f.yaml" | strip_cluster_scope /dev/stdin > "$TMP/$f.yaml"
done

# 4) 控制台：nginx 反代目标换成测试栈 Service（控制台不建 Ingress）
sed "s/fastarch-platform.svc.cluster.local/$NS.svc.cluster.local/g" \
  "$ROOT/frontend-service/admin-web/nginx.conf" > "$TMP/default.conf"
kubectl create configmap console-nginx -n "$NS" --from-file=default.conf="$TMP/default.conf" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null

kubectl apply -f "$TMP/iam-config.yaml"
kubectl apply -f "$TMP/cd-config.yaml"
for f in iam-app cd-app sender-app flow-app home-app; do kubectl apply -f "$TMP/$f.yaml"; done
kubectl apply -f "$DEPLOY/test-stack/console.yaml"

# 5) 测试栈 cd 复用平台的 ClusterRole，但绑定必须另起名字，不能覆盖 fastarch-cd
kubectl create clusterrolebinding fastarch-cd-test --clusterrole=fastarch-cd \
  --serviceaccount="$NS:cd" --dry-run=client -o yaml | kubectl apply -f - >/dev/null

# 5) 测试栈不占 Ingress 的 host（平台栈已用 console.fastarch.local 和 host-less `/`）
kubectl -n "$NS" delete ingress --all --ignore-not-found >/dev/null

# 6) cd 的发布命名空间是 "fastarch-" + 环境 code：把测试库里的 dev 环境改成 tdev，
#    这样测试栈发布落在 fastarch-tdev，碰不到 fastarch-dev。
docker exec fastarch-mysql mysql -uroot -pmysql12345678 -e \
  "update cd_test.t_environment set code='tdev', name='测试环境' where code='dev';" 2>/dev/null || true

kubectl -n "$NS" get deploy,svc
echo
echo "访问：kubectl -n $NS port-forward svc/console 8090:80  →  http://127.0.0.1:8090"
