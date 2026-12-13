#!/bin/sh
# 测试栈回归：一条命令验证「登录 → 各应用关键接口 → 一次真实 tdev 发布」。
#
# 用法（先在 WSL 里把 console 的 8090 转发起来）：
#   BASE=http://127.0.0.1:8090 sh deploy/test-stack/smoke.sh
#   SMOKE_PIPELINE=crashprobe sh deploy/test-stack/smoke.sh   # 换流水线
#
# 退出码 0 = 全通过，1 = 有失败项。发布失败会把环境置 degraded，脚本会打印
# 运行详情地址与错误原文，修好后再跑一次即可转回 ready。
set -u

BASE=${BASE:-http://127.0.0.1:8090}
SMOKE_USER=${SMOKE_USER:-t_super}
SMOKE_PASS=${SMOKE_PASS:-Test@12345}
SMOKE_PIPELINE=${SMOKE_PIPELINE:-tprobe}
SMOKE_ENV=${SMOKE_ENV:-tdev}
SMOKE_NS=${SMOKE_NS:-default}
POLL=${POLL:-12}
TRIES=${TRIES:-15}

BODY=$(mktemp)
FAILED=0
TOKEN=""

ok()   { printf '  \033[32mPASS\033[0m %s\n' "$1"; }
bad()  { printf '  \033[31mFAIL\033[0m %s\n' "$1"; FAILED=$((FAILED + 1)); }
note() { printf '  ---- %s\n' "$1"; }

# field <name> [file]：从 JSON 里取第一个字符串字段，够用即可，不引 jq。
field() {
	f=${2:-$BODY}
	sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p" "$f" | head -1
}

# api <方法> <路径> <期望状态码> <说明> [额外 curl 参数...]
api() {
	method=$1; path=$2; want=$3; desc=$4
	shift 4
	code=$(curl -s -o "$BODY" -w '%{http_code}' -X "$method" "$BASE$path" \
		-H "Authorization: Bearer $TOKEN" -H "x-fa-namespace-code: $SMOKE_NS" \
		-H 'Content-Type: application/json' "$@")
	if [ "$code" = "$want" ]; then
		ok "$desc（$code）"
	else
		bad "$desc：期望 $want，实际 $code —— $(head -c 200 "$BODY")"
	fi
}

echo "== 1/3 登录"
code=$(curl -s -o "$BODY" -w '%{http_code}' -X POST "$BASE/authentication/password-auth" \
	-H 'Content-Type: application/json' \
	-d "{\"identifier\":\"$SMOKE_USER\",\"password\":\"$SMOKE_PASS\"}")
TOKEN=$(field accessToken)
if [ "$code" = "200" ] && [ -n "$TOKEN" ]; then
	ok "登录 $SMOKE_USER（$code）"
else
	bad "登录 $SMOKE_USER 失败：$code —— $(head -c 200 "$BODY")"
	echo "登录不过就没法继续，先检查 console 是否可访问：$BASE"
	rm -f "$BODY"; exit 1
fi

echo "== 2/3 各应用关键接口"
api GET /account/accounts 200 "IAM 账号列表"
api GET /authorization/roles 200 "IAM 角色列表"
api GET /authorization/permissions 200 "IAM 权限列表"
api GET /namespace/namespaces 200 "IAM 命名空间列表"
api GET /sender/templates 200 "Sender 模板列表"
api GET /sender/records 200 "Sender 发送记录"
api GET /flow/tasks 200 "Flow 任务列表"
api GET /flow/me 200 "Flow 当前身份"
api GET /home/homepage 200 "Home 官网内容"
api GET /home/homepage/releases 200 "Home 发布记录"
api GET /cd/pipelines 200 "CD 流水线列表"
api GET /cd/environments 200 "CD 环境列表"
api GET /cd/release-overview 200 "CD 发布总览"
api GET /cd/git/repos 200 "CD Git 仓库"

echo "== 3/3 真实发布：$SMOKE_PIPELINE → $SMOKE_ENV"
VERSION="smoke-$(date +%m%d%H%M%S)"
code=$(curl -s -o "$BODY" -w '%{http_code}' -X POST "$BASE/cd/runs" \
	-H "Authorization: Bearer $TOKEN" -H "x-fa-namespace-code: $SMOKE_NS" \
	-H 'Content-Type: application/json' \
	-d "{\"pipeline\":\"$SMOKE_PIPELINE\",\"environment\":\"$SMOKE_ENV\",\"version\":\"$VERSION\"}")
RUN=$(field id)
if [ "$code" != "200" ] || [ -z "$RUN" ]; then
	bad "触发发布失败：$code —— $(head -c 300 "$BODY")"
	rm -f "$BODY"; echo; echo "结果：$FAILED 项失败"; exit 1
fi
ok "已触发运行 #$RUN（$VERSION）"

i=0
STATUS=""
while [ "$i" -lt "$TRIES" ]; do
	i=$((i + 1))
	sleep "$POLL"
	curl -s -o "$BODY" "$BASE/cd/runs/$RUN" \
		-H "Authorization: Bearer $TOKEN" -H "x-fa-namespace-code: $SMOKE_NS"
	# run 对象在响应最前面，先截一段再取，避免抓到嵌套 pipeline/stages 的同名字段。
	HEAD=$(head -c 500 "$BODY")
	STATUS=$(echo "$HEAD" | sed -n 's/.*"status":"\([a-z_]*\)".*/\1/p' | head -1)
	STAGE=$(echo "$HEAD" | sed -n 's/.*"stage":"\([a-z_]*\)".*/\1/p' | head -1)
	note "第 $i 次轮询：status=$STATUS stage=$STAGE"
	case "$STATUS" in succeeded|failed) break ;; esac
done

if [ "$STATUS" = "succeeded" ]; then
	ok "运行 #$RUN 成功"
	# 五个阶段必须都是 succeeded，缺阶段（比如 push 被跳过）也算不完整。
	STAGES=$(grep -o '"status":"succeeded"' "$BODY" | wc -l | tr -d ' ')
	if [ "${STAGES:-0}" -ge 6 ]; then
		ok "阶段齐全（checkout/build/push/deploy/verify 全 succeeded）"
	else
		bad "阶段不完整：只有 ${STAGES:-0} 处 succeeded（含运行本身应为 6）"
	fi
else
	bad "运行 #$RUN 未成功：status=$STATUS"
	ERR=$(field error)
	[ -n "$ERR" ] && note "错误：$(echo "$ERR" | head -c 500)"
	note "详情：$BASE/cd/releases/$RUN"
fi

echo
if [ "$FAILED" -eq 0 ]; then
	echo "结果：全部通过"
	rm -f "$BODY"; exit 0
fi
echo "结果：$FAILED 项失败"
rm -f "$BODY"; exit 1
