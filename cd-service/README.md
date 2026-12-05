# CICD — 团队持续交付平台（Phase 2）

CICD 是面向小团队的轻量持续交付控制台：Git push / tag 自动触发 dev 发布，
构建镜像 → 部署容器 → 健康校验一条链路跑完；生产环境内置人工审批，出错自动回退上一版本。
登录接入公司 IAM，操作者与审批人都是真实账号。

- 形态：Go 单二进制 + 内嵌单页控制台 + MySQL，运行时用本机 `wslc`（WSL2 容器）创建容器
- 监听：仅 `127.0.0.1:8084`（回环地址，不对外暴露）
- 登录：公司 IAM 账号；`cicd_admin` 为演示账号。`basic_fallback` 保留本机 `admin / cicd-admin` 应急
- 触发：GitHub / GitLab Webhook 签名校验后自动发 dev，生产仍需审批

## 快速开始

前置：MySQL 可连、`wslc` 可用、Go 1.23+、公司 IAM HTTP 服务可连（默认 `127.0.0.1:8080`）。

```powershell
# 1. 建库
mysql -uroot -pmysql12345678 -e "CREATE DATABASE IF NOT EXISTS cd_dev DEFAULT CHARSET utf8mb4"

# 2. 编译与启动（在 cd-service 目录）
go build -o ..\.tmp\cd-service.exe .
..\.tmp\cd-service.exe -c conf\config.yaml

# 3. 自检
curl.exe -i http://127.0.0.1:8084/healthz
# Basic 兜底（basic_fallback=true 时）
curl.exe -u admin:cicd-admin http://127.0.0.1:8084/api/me

# 4. IAM 登录（返回 303，浏览器保留 Cookie）
curl.exe -i -c cookies.txt -H "Content-Type: application/x-www-form-urlencoded" `
  --data "identifier=cicd_admin&password=cicd-2026&next=/" `
  http://127.0.0.1:8084/auth/login
curl.exe -b cookies.txt http://127.0.0.1:8084/api/me
```

首次启动会自动执行迁移（`pkg/migrate/migrations` 内嵌），写入演示流水线 `demo-web`
与环境 `dev`(8088)、`prod`(8089)。控制台打开 <http://127.0.0.1:8084/>。

## 发起一次发布

```powershell
$auth = "admin:cicd-admin"
# dev：构建 + 部署 + 校验，一步到底
curl.exe -u $auth -H "Content-Type: application/json" `
  -d '{"pipeline":"demo-web","environment":"dev","version":"1.0.0"}' `
  http://127.0.0.1:8084/api/runs

# prod：构建完成后停在 awaiting_approval，等待人工批准
curl.exe -u $auth -H "Content-Type: application/json" `
  -d '{"pipeline":"demo-web","environment":"prod","version":"1.0.0"}' `
  http://127.0.0.1:8084/api/runs
curl.exe -u $auth -H "Content-Type: application/json" `
  -d '{"comment":"验证通过，同意发布"}' `
  http://127.0.0.1:8084/api/runs/<id>/approve

# 拒绝
curl.exe -u $auth -H "Content-Type: application/json" `
  -d '{"comment":"版本不符合预期"}' `
  http://127.0.0.1:8084/api/runs/<id>/reject
```

回滚是把上一版本重新部署一遍，不重新构建、不需要审批：

```powershell
curl.exe -u $auth -X POST http://127.0.0.1:8084/api/environments/dev/rollback
```

## Git Webhook 自动触发

`demo-web` 的本地配置（迁移 `000003_phase2.sql` 已写入）：

- 仓库：`github.com/linjunhao1997/fastarch`
- 分支：`main`
- 版本策略：`commit`（普通 push 用 `sha-<前7位>`；tag 始终用 tag 名）
- 目标环境：`dev`
- Secret：见 `SELECT webhook_secret FROM t_pipeline WHERE code='demo-web'`，页面只显示「已配置」

GitHub 配置：Payload URL 填 `http://<host>:8084/api/webhooks/git/demo-web`，Content-Type `application/json`，
Secret 与库中一致，事件选 `push`。GitLab 则用 Secret Token（`X-Gitlab-Token`）。

手动验证（PowerShell，GitHub 签名）：

```powershell
# 先查库拿现值：SELECT webhook_secret FROM t_pipeline WHERE code='demo-web';
$secret = "<上一步查到的 webhook_secret>"
$body = '{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}'
$mac = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes($secret))
$sig = "sha256=" + [BitConverter]::ToString($mac.ComputeHash([Text.Encoding]::UTF8.GetBytes($body))).Replace('-','').ToLower()
curl.exe -i -X POST -H "X-GitHub-Event: push" -H "X-Hub-Signature-256: $sig" `
  -H "Content-Type: application/json" --data $body `
  http://127.0.0.1:8084/api/webhooks/git/demo-web
```

返回 `202 {"status":"accepted","run_id":...}`；错分支/错仓库返回 `ignored`；坏签名返回 401。
每次调用都写入 `t_webhook_event`，控制台流水线卡片显示最近 5 条。

## IAM 登录与权限

- 登录页 `/login` 调用 IAM `/authentication/password-auth`（header `x-fa-app-code: cicd`），
  校验 JWT 签名、`exp`、`admittedAppIds` 是否含 CICD 应用 id。
- 会话：HttpOnly `cicd_session`（IAM access token，30 分钟）+ 可读 `cicd_csrf`；
  Cookie 模式的写请求必须带 `X-CSRF-Token`。
- 权限：所有准入用户可查看与发起发布；生产审批要求 `isAdmin=true` 或用户名在
  `iam.approver_usernames`。审批记录写 IAM `username`。
- API 仍支持 `Authorization: Bearer <IAM token>`，供 CI/脚本使用，不需要 CSRF。
- 统一控制台单点进入：IAM 登录成功时已下发同主机 HttpOnly `authorization` Cookie；CICD
  配置 `iam.sso_cookie: authorization`，仅在 `GET /?sso=1` 时校验该 Cookie 并换成本服务
  HttpOnly 会话，URL 不携带 token。普通访问 `/` 与退出后的 `/login` 不会自动使用该 Cookie。
- `iam.basic_fallback: true` 保留 Basic 应急；上公网前必须关闭并启用 TLS（`cookie_secure: true`）。

## 密钥轮换

1. 生成新 secret，更新 `t_pipeline.webhook_secret`；
2. 同步更新 GitHub/GitLab Webhook 配置；
3. 旧签名立即失效，页面与日志不会显示 secret 明文。

## API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活探针，免鉴权，返回 `ok` |
| GET | `/login` | IAM 登录页；已登录跳 `/` |
| POST | `/auth/login` | 表单 `identifier,password,next`，成功 303 |
| POST | `/auth/logout` | 清会话，需 CSRF |
| GET | `/api/me` | 当前身份与 `can_run/can_approve` |
| POST | `/api/webhooks/git/{code}` | GitHub/GitLab Webhook，独立验签 |
| GET | `/api/webhooks?limit=` | 最近触发审计记录 |
| GET | `/api/overview` | 流水线、环境、待审批、最近运行汇总 |
| GET | `/api/pipelines` | 流水线列表（含 Webhook 触发配置，密钥不下发） |
| GET | `/api/environments` | 环境及当前/上一版本 |
| GET | `/api/runs?limit=` | 运行记录 |
| POST | `/api/runs` | 发起发布 `{pipeline,environment,version}` |
| GET | `/api/runs/{id}` | 运行详情（含完整阶段日志） |
| POST | `/api/runs/{id}/approve` | 批准，body `{"comment":"…"}`，需审批权限 |
| POST | `/api/runs/{id}/reject` | 拒绝，body `{"comment":"…"}`，需审批权限 |
| POST | `/api/environments/{code}/rollback` | 回滚到上一版本 |

错误约定：`400` 参数/版本非法，`401` 未认证/签名错误，`403` 无权限/未准入/CSRF 失败，
`404` 资源不存在/Webhook 未配置，`409` 同环境已有进行中的发布，`413` Webhook body 超 1MB，
`500` 内部错误，`502` IAM 不可用。响应体统一为 `{"code":"…","error":"…"}`。

## 状态机

```
pending → running(build) → [prod: awaiting_approval] → deploy → verify → succeeded
                                        ↘ rejected
任意阶段失败 → failed（部署/校验失败时自动尝试回退上一版本，成功则环境为 degraded）
rollback = 新的一条 kind=rollback 记录，只做 deploy/verify
```

同一环境同一时刻只允许一条进行中的运行（进程内互斥锁 + DB 活跃检查，冲突返回 409）。
服务启动时会把遗留的 `pending/running/awaiting_approval` 运行标记为 `failed`，
错误信息为 `interrupted by platform restart`，避免界面出现永远转圈的记录。

## 目录

```
cd-service/
├── main.go                 进程入口（转 cmd.Execute）
├── cmd/root.go             cobra：serve/web/grpc/http 子命令与依赖装配
├── conf/                   配置加载与 config.yaml
├── pkg/model/              6 张表：流水线/环境/运行/发布指针/审批/Webhook 审计
├── pkg/migrate/            内嵌 SQL 迁移与演示种子（含 000005 管控面菜单/字典）
├── pkg/runner/             Runner 接口 + wslc 实现（build/deploy/verify/stop）
├── pkg/release/            发布状态机、审批、回滚、并发控制、失败恢复
├── pkg/auth/               IAM JWT 校验、Cookie/CSRF 会话、权限快照
├── pkg/iam/                IAM password-auth HTTP 客户端
├── pkg/gitwebhook/         GitHub/GitLab 验签、payload 解析、分支/仓库匹配
├── pkg/runtime/docker/     Docker Engine HTTP 客户端（日志解复用/exec/tar 构建）
├── pkg/runtime/k8s/        client-go 适配层（工作负载/Pod/日志/SPDY exec）
├── pkg/control/            管控面服务实现、方法权限映射、菜单字典钩子
├── server/                 REST 路由、登录/Webhook、权限中间件、错误映射
├── server/control.go       管控面 gRPC/gateway 装配与流式判权拦截器
├── web/                    内嵌登录页与控制台
└── examples/demo-web/      演示站点（nginx:alpine，构建时注入版本号）
```

## 常见故障

| 现象 | 排查 |
| --- | --- |
| 启动报 `dial tcp 127.0.0.1:3306` | MySQL 未启动或 DSN 账号密码不对，检查 `conf/config.yaml` |
| 发布卡在 build 或报 `wslc build` 失败 | `wslc version`、`wslc images` 是否正常；镜像站 `docker.1ms.run` 是否可达 |
| 部署成功但页面打不开 | `wslc list` 看端口映射；本机 8088/8089 是否被占用 |
| 健康检查失败 | 运行详情里看 `[verify] GET …` 的 HTTP 状态；确认容器内 `/healthz` 可访问 |
| 409 环境有发布会话 | 等当前运行结束；若进程异常退出，重启服务会自动清理遗留运行 |
| 忘记密码 | 设置环境变量 `CD_PASSWORD` 后重启，或用默认账号 |

## 安全说明

- 仅监听回环地址，不提供公网入口；上公网前必须加反向代理、TLS，并关闭 `basic_fallback`、开启 `cookie_secure`。
- IAM JWT 使用 HS256 共享密钥；当前为本地演示密钥，生产应改为配置注入或 KMS，禁止写入仓库。
- 版本号白名单正则 `^[A-Za-z0-9._-]{1,32}$`，容器名由平台拼装，命令不经 shell 解释。
- Webhook 必须验签；密钥只存库、不下发 API/页面/日志；审计只存 SHA-256 payload hash，不存原文。
- 镜像与容器操作全部走 `wslc` 子进程，参数以数组传递，避免命令注入。
## 管控面（容器 / Kubernetes）

同一个二进制除既有发布控制台外，还提供一套面向宿主运行时的管控面：
idl/proto/cd 定义契约 → gRPC 服务 + grpc-gateway → admin-web /cd 控制台（React + AntD）。
判权统一走 IAM 权限码（应用 `cd`，35 个码，迁移 `iam-service/.../000023_cd.up.sql`），
菜单/字典落 cd 库（`000005_control.sql`）。

- 进程形态：`cd-service serve` 一次拉起三个监听；也可 `web` / `grpc` / `http` 单独起
  - 既有控制台 REST：`127.0.0.1:8084`
  - 管控面 gRPC：`127.0.0.1:9094`
  - 管控面 gateway（前端走这里）：`127.0.0.1:8085`
- 运行时连接（`conf/config.yaml` 的 `control` 段）
  - Docker：`docker_host: tcp://127.0.0.1:2375`（WSL2 里 dockerd 暴露 TCP，仅本机开发用；
    等价于本机 root 权限，不要对公网开放）
  - K8s：`clusters[]` 每项一份 kubeconfig；本机 kind 用
    `D:\wsl\k8s-kind\kubeconfig-dev.yaml`（context `kind-dev`）
- 能力面
  - 容器：列表/详情/启停/重启/删除、日志跟随（TTY 与非 TTY 两种流）、一次性 exec
  - 镜像：列表/删除、以宿主目录为上下文的流式 `docker build`
  - 集群：集群探活与规模概览、命名空间、节点
  - 工作负载：deployment/statefulset/daemonset 列表、创建、扩缩容、滚动重启、删除
  - Pod：列表、删除、日志跟随、一次性 exec；命名空间最近事件
- 权限码与方法一一对应，见 `pkg/control/method_permissions.go`；流式方法（日志/构建）
  由自写 stream 拦截器补判权，未登记的方法一律拒绝（fail-closed）。

### 冒烟（本机 WSL2 + kind）

`powershell
# 0) 确保 WSL 常驻（否则 Windows→WSL 的 localhost 转发会掉）：另开一个窗口
wsl -d Ubuntu-24.04 -u root -e sleep infinity
wsl -d Ubuntu-24.04 -u root -e bash -c "systemctl start docker; docker start dev-control-plane"

# 1) 起 IAM（提供 gRPC 判权）与 cd-service
#    需要 MYSQL_PASSWORD / FA_JWT_SECRET 环境变量
go build -o ..\.tmp\iam-service.exe ..\iam-service   # 或在 iam-service 目录构建
..\.tmp\iam-service.exe grpc ; ..\.tmp\iam-service.exe http
go build -o ..\.tmp\cd-service.exe . ; ..\.tmp\cd-service.exe serve -c conf\config.yaml

# 2) 登录拿 Cookie，再调管控面
curl.exe -c ck.txt -H "Content-Type: application/json" -d "{\"identifier\":\"admin\",\"password\":\"admin123\"}" http://127.0.0.1:8080/authentication/password-auth
curl.exe -b ck.txt http://127.0.0.1:8085/cd/clusters
curl.exe -b ck.txt "http://127.0.0.1:8085/cd/clusters/local-kind/summary"
curl.exe -N -b ck.txt "http://127.0.0.1:8085/cd/containers/<id>/logs?tail=20&follow=true"
`

前端：`pnpm dev` 后打开 `/cd/containers`（vite 把 `/cd` 代理到 8085）。
