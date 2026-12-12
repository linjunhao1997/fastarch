# CICD — 团队持续交付平台

CICD 是面向小团队的轻量持续交付平台：Git push / tag 自动触发 dev 发布，
构建镜像 → 部署容器 → 健康校验一条链路跑完；生产环境内置人工审批，出错自动回退上一版本。
发布链路与容器/K8s 管控面统一由 `admin-web` 的 `/cd` 控制台承载，不再有独立 8084 控制台。

- 形态：Go 单二进制 + gRPC + grpc-gateway + MySQL，运行时用本机 Docker Engine 创建容器
- 监听：gRPC `127.0.0.1:9094`，gateway `0.0.0.0:8085`（让 WSL 容器能回调 Webhook；本机仍可用 `127.0.0.1`）
  - Windows 动态端口范围默认 `1024–15000`，Hyper-V/WSL 可能整段租走（如 `8051–8150`），
    导致 `8085` bind 失败（`WSAEACCES`）。此时用 `CD_HTTP_PORT=18085`、
    `CD_HTTP_ADDR=0.0.0.0` 覆盖，前端 vite 用 `CD_GATEWAY=http://127.0.0.1:18085` 指向同一端口。
- 镜像与容器的位置：`runtime.cli: docker` 时构建与部署都走 `control.docker_host` 指向的
  Docker Engine API，镜像落在 Docker 自己的镜像库里（`docker images` 可见、可 push、
  控制台镜像列表也能读到）。`runtime.cli: wslc` 是旧载体，镜像在 wslc 私有存储里，
  `docker images` 看不到。
- WSL2 里跑 dockerd 时注意 WSL 的空闲关机：VM 一停，`cicd-*` 容器全部变
  `Exited (255)`、`127.0.0.1:2375` 也会连接被拒。放宽 `%USERPROFILE%\.wslconfig`
  的 `[wsl2] vmIdleTimeout`，或保持一个常驻 WSL 会话即可。
- 登录：IAM 统一登录（`admin-web` 登录态）；权限走 IAM 权限码，应用 `cd`
- 触发：控制台「发起发布」，或 GitHub / GitLab / Gitea Webhook 签名校验后自动发 dev

## 快速开始

> 本节为**本地调试**流程（Windows 宿主形态），属 `docs/ci/local-ci-wsl2.md` §2 注记的运行形态例外；
> 构建、单测与验收证据仍必须在 WSL2 内经 `scripts/ci-wsl2.sh` 产出。

前置：MySQL 可连、Docker Engine 可连（`control.docker_host`，WSL2 下把 dockerd 暴露到
`127.0.0.1:2375`）、`git` 可用、Go 1.23+、IAM gRPC（默认 `127.0.0.1:9090`）可连。

```powershell
# 1. 建库（口令经 MYSQL_PASSWORD 环境变量注入，勿明文写进文档/脚本）
mysql -uroot -p"$env:MYSQL_PASSWORD" -e "CREATE DATABASE IF NOT EXISTS cd_dev DEFAULT CHARSET utf8mb4"

# 2. 编译与启动（在 cd-service 目录）
go build -o ..\.tmp\cd-service.exe .
..\.tmp\cd-service.exe serve -c conf\config.yaml

# 3. 自检（gateway 健康检查）
curl.exe -i http://127.0.0.1:8085/healthz

# 4. IAM 登录拿 Cookie（浏览器/Cookie 容器均可；IAM HTTP 本机默认 18081）
curl.exe -c ck.txt -H "Content-Type: application/json" `
  -d "{\"identifier\":\"admin\",\"password\":\"admin123\"}" `
  http://127.0.0.1:18081/authentication/password-auth
curl.exe -b ck.txt http://127.0.0.1:8085/cd/pipelines
```

首次启动会自动执行迁移（`pkg/migrate/migrations` 内嵌），写入演示流水线 `demo-web`
与环境 `dev`(8088)、`prod`(8089)；`000006_release.sql` 追加发布菜单，
`000007_run_stage.sql` 建 `t_run_stage` 阶段表，`000008_git_source.sql` 给运行加
`source_ref` / `commit_sha`。

前端：在 `frontend-service/admin-web` 执行 `pnpm dev`，打开 `/cd/pipelines` 与 `/cd/releases`
（vite 把 `/cd` 代理到 8085）。流水线页支持新建/编辑/停用；运行详情展示分阶段时间线。

## 流水线配置（M0）

- 新建：`POST /cd/pipelines`，body 为完整配置；`code` 创建后不可改。
- 更新：`PUT /cd/pipelines/{code}`，body 直接是配置对象（不含 code 包装层）。
  `webhook_secret` 留空表示保留原密钥，页面只显示是否已配置。
- 停用：`POST /cd/pipelines/{code}/disable`，保留历史运行与审计，不做硬删除；
  有 `pending/running/awaiting_approval` 运行时会拒绝停用。
- 校验：`code` 匹配 `^[A-Za-z0-9._-]{1,64}$` 且唯一；`image` 非空且无空白；
  `repo_url` 必填，支持 HTTPS / SSH / `git@host:path` 与裸域名路径（自动补 `https://`）；
  `build_context` 是仓库内相对路径，不能是绝对路径、不能含 `..`；端口 1–65535；
  `health_path` 为空按 `/healthz`、非空必须以 `/` 开头；版本策略仅 `commit|tag`；
  Webhook 密钥非空时至少 16 位。
- 运行阶段写入 `t_run_stage`（主链 `checkout/build/push/deploy/verify`，另有
  `approval/rollback` 阶段行，见「阶段拆分与产物台账」节；常量定义在 `pkg/model/model.go`），
  阶段日志按开始偏移量切片；`t_run.log` 仍保留完整日志。旧运行没有阶段行，
  详情返回空 `stages`，页面回退显示“历史运行 + 完整日志”。

## 源码获取（Git-only）

流水线只从 Git 取代码，不再支持直接构建本机目录；想构建未提交的本地代码请用镜像页的本地构建。

- 每次运行先 clone 到 `<server.work_dir>/builds/<pipeline>-<run_id>`，再以
  `<checkout>/<build_context>` 为 Docker 构建上下文；运行结束（成功或失败）删除 checkout。
- 分支过滤是单一精确分支时，手工发布会 clone 该分支；为空、含 `*` 或逗号时 clone 远端默认分支。
- Webhook 触发会把事件里的 `branch/tag` 与 `commit_sha` 传给运行；clone 后 checkout 到精确提交，
  实际 HEAD 写入 `t_run.commit_sha`，失败会明确报“HEAD 与期望提交不一致”。
- 认证：
  - HTTPS / HTTP 私有仓库：设置环境变量 `CD_GIT_TOKEN`（或 `source.token`），以
    `x-access-token` 注入；自建 Gitea 的 `http://127.0.0.1:3000/...` 同样会注入；
  - SSH：依赖构建机的 SSH agent / key，仓库地址用 `git@host:group/repo.git`。
- 代理：clone 时会把仓库主机并入 `NO_PROXY`，开发机配了 `http_proxy` 也能访问本机
  Gitea；其它域名仍走系统代理。
- `source.git_bin` 默认 `git`，`source.depth` 默认 1；浅克隆找不到目标提交时会补
  `git fetch --depth 1 origin <sha>` 再 checkout。
- 构建上下文目录必须存在且包含 `Dockerfile`，否则在 build 阶段直接失败并给出原因。

## Git 仓库与分支选择

流水线表单支持从 Git 托管平台选择仓库，再选择该仓库的分支；也可以直接粘贴仓库地址。

- `source.provider: github` 时，`GET /cd/git/repos` 用 `source.api_base`（默认
  `https://api.github.com`）和 `CD_GIT_TOKEN` / `source.token` 列出 Token 可见仓库；
  GitHub Enterprise 把 `api_base` 改成 `https://<host>/api/v3`。
- `source.provider: gitea` 时，`api_base` 填自建 Gitea 的
  `http(s)://<host>/api/v1`，`CD_GIT_TOKEN` 用 Gitea 生成的访问令牌；
  本地 WSL 示例：

  ```bash
  export CD_GIT_PROVIDER=gitea
  export CD_GIT_API_BASE=http://127.0.0.1:3000/api/v1
  export CD_GIT_TOKEN=<Gitea token>
  ```

  Gitea Token 至少需要 `read:repository`、`read:user`；仓库下拉和分支查询都走
  `/api/v1/user/repos` 与 `/api/v1/repos/{owner}/{repo}/branches`。
  可在 Gitea「设置 → 应用 → 生成令牌」创建，或用
  `gitea admin user generate-access-token` 生成。
- Token 只存服务端，不下发前端。
- 仓库列表最多取最近更新的 500 个；返回 `has_more=true` 时表单会提示直接粘贴地址。
- 分支选择：GitHub 仓库走 `GET /repos/{owner}/{repo}/branches`；Gitea 仓库走
  `GET /api/v1/repos/{owner}/{repo}/branches`；其它地址或 API 不可用时回退到
  `git ls-remote --symref <repo>`，只解析 `refs/heads/*`，默认分支从 `HEAD` 符号引用读取。
- `source.provider: generic` 时不提供仓库列表，只保留已填写仓库地址的分支查询。
- 接口权限统一用 `cd.pipeline.manage`：
  - `GET /cd/git/repos?query=&limit=`
  - `GET /cd/git/branches?repository=&query=&limit=`


## 推送代码到 Git 托管平台（cd-service 不负责 push）

cd-service 的 Git 能力只有两条：按流水线 `clone` 指定分支/提交；调用 provider API
查询仓库和分支。它**不会**把本地代码 push 到 GitHub/Gitea，也不需要写权限令牌。
代码推送由开发机的 `git` 客户端完成，cd-service 与推送之间只有“读同一个仓库”的关系。

### 推送前需要准备

1. 目标仓库已存在，当前账号有写权限。Gitea 空仓库可以直接 push 首个分支。
2. 生成一个**写令牌**（不要复用 cd-service 的只读令牌）：

   ```bash
   # 在 Gitea 所在 WSL 执行；--raw 才会输出明文
   docker exec -u git gitea gitea admin user generate-access-token \
     --username admin --token-name fastarch-push --raw \
     --scopes write:repository,write:user \
     > ~/gitea/push-token.txt
   chmod 600 ~/gitea/push-token.txt
   ```

   也可以在 Gitea「设置 → 应用 → 生成令牌」创建，勾选
   `write:repository`、`write:user`。
3. 配置 remote。remote URL 本身不要带令牌，推送时再提供凭据：

   ```powershell
   git remote add gitea http://127.0.0.1:3000/admin/fastarch.git
   # 交互式推送：Username 填 admin，Password 填写令牌
   git push gitea main feat/0-cd-control-plane
   ```

   非交互环境可临时把令牌拼进 URL，推完立刻把 remote 改回无令牌地址：

   ```powershell
   $token = (wsl -e sh -lc 'cat ~/gitea/push-token.txt').Trim()
   $env:HTTP_PROXY = ''; $env:HTTPS_PROXY = ''; $env:NO_PROXY = '127.0.0.1,localhost'
   git -c http.proxy= push "http://admin:$token@127.0.0.1:3000/admin/fastarch.git" `
     main feat/0-cd-control-plane
   git remote set-url gitea http://127.0.0.1:3000/admin/fastarch.git
   ```

   本机 Gitea 在 `127.0.0.1`，如果 shell 配了 `http_proxy`（例如 `127.0.0.1:7890`），
   `git` 会走代理并报连接失败；上面的 `http.proxy=` 与 `NO_PROXY` 是必需的。
   WSL 镜像网络下明文 HTTP 走 h2c 可能报 `Empty reply from server`，
   加 `-c http.version=HTTP/1.1` 即可。

### cd-service 侧需要配置什么

cd-service 只配置**只读**访问，供流水线 clone 和仓库/分支下拉使用：

| 配置项 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `source.provider` | `CD_GIT_PROVIDER` | `github` | `github` / `gitea` / `generic` |
| `source.api_base` | `CD_GIT_API_BASE` | GitHub `https://api.github.com`；Gitea `http://127.0.0.1:3000/api/v1` | Gitea 必须带 `/api/v1` |
| `source.token` | `CD_GIT_TOKEN` | 空 | Gitea 只读令牌，scope 至少 `read:repository,read:user` |
| `source.api_timeout_seconds` | — | `20` | 仓库/分支 API 超时 |
| `source.git_bin` | — | `git` | 流水线 clone、`git ls-remote` 兜底使用的 Git |
| `source.depth` | — | `1` | 浅克隆深度 |

优先级：`source.provider`、`source.api_base` 会被环境变量覆盖；`source.token` 是
YAML 非空优先，留空时才读 `CD_GIT_TOKEN`。环境变量只在进程启动时读取，改完要重启
cd-service。推荐不要把 Gitea 地址写进产品默认配置，用环境变量按部署环境注入：

```powershell
$env:CD_GIT_PROVIDER = 'gitea'
$env:CD_GIT_API_BASE = 'http://127.0.0.1:3000/api/v1'
$env:CD_GIT_TOKEN = (wsl -e sh -lc 'cat ~/gitea/cd-token.txt').Trim()
# 然后在 cd-service 目录启动 serve
```

私有仓库的流水线 `clone` 也使用同一个 `CD_GIT_TOKEN`；Gitea 令牌需有
`read:repository`，否则 clone 会 401/403。`CD_GIT_TOKEN` **不要**配写令牌：
cd-service 不需要 push 权限，泄露只读令牌的影响面更小。

## 发起一次发布

```powershell
# dev：构建 + 部署 + 校验，一步到底
curl.exe -b ck.txt -H "Content-Type: application/json" `
  -d '{"pipeline":"demo-web","environment":"dev","version":"1.0.0"}' `
  http://127.0.0.1:8085/cd/runs

# prod：构建完成后停在 awaiting_approval，等待人工批准
curl.exe -b ck.txt -H "Content-Type: application/json" `
  -d '{"pipeline":"demo-web","environment":"prod","version":"1.0.0"}' `
  http://127.0.0.1:8085/cd/runs
curl.exe -b ck.txt -H "Content-Type: application/json" `
  -d '{"comment":"验证通过，同意发布"}' `
  http://127.0.0.1:8085/cd/runs/<id>/approve

# 拒绝
curl.exe -b ck.txt -H "Content-Type: application/json" `
  -d '{"comment":"版本不符合预期"}' `
  http://127.0.0.1:8085/cd/runs/<id>/reject
```

回滚是把上一版本重新部署一遍，不重新构建、不需要审批：

```powershell
curl.exe -b ck.txt -X POST -H "Content-Type: application/json" `
  -d '{"comment":"回滚验证"}' http://127.0.0.1:8085/cd/environments/dev/rollback
```

## Git Webhook 自动触发

`demo-web` 的本地配置（迁移 `000003_phase2.sql` 已写入）：

- 仓库：`github.com/linjunhao1997/fastarch`
- 分支：`main`
- 版本策略：`commit`（普通 push 用 `sha-<前7位>`；tag 始终用 tag 名）
- 目标环境：`dev`
- Secret：见 `SELECT webhook_secret FROM t_pipeline WHERE code='demo-web'`，页面只显示「已配置」

GitHub 配置：Payload URL 填 `http://<host>:8085/api/webhooks/git/demo-web`，Content-Type `application/json`，
Secret 与库中一致，事件选 `push`。GitLab 则用 Secret Token（`X-Gitlab-Token`）。

> 原 8084 的 `/api/webhooks/git/{pipeline}` 已迁到 gateway 8085，仓库侧 Webhook URL 需要同步修改。

### Gitea Webhook

Gitea 的通用 JSON Webhook 已支持：

- 识别头：`X-Gitea-Event`、`X-Gitea-Signature`、`X-Gitea-Delivery`；
- 验签：`X-Gitea-Signature` 是请求体的 HMAC-SHA256 裸 hex（无 `sha256=` 前缀），
  代码也兼容带前缀的写法；
- 事件：`push`（分支和 tag）会触发发布，`ping` 返回 `pong`；`create`、`delete`、
  `pull_request` 等其它事件返回 `bad_payload`，不会启动发布。

Gitea 会同时下发 GitHub 兼容头（`X-GitHub-Event`、`X-Hub-Signature-256`），
`gitwebhook.Detect` 已把 Gitea 放在 GitHub 前面判断，避免被误识别。

Gitea 仓库侧配置：

1. 仓库 → 设置 → Webhooks → 添加 Webhook，目标 URL 填
   `http://<Windows 可达地址>:8085/api/webhooks/git/<pipeline-code>`；
2. Content-Type 选 `application/json`，Secret 填流水线的 `webhook_secret`（至少 16 位）；
3. 事件勾选 `push`；
4. 流水线的 `repo_url` 必须能匹配 Gitea 负载里的 `repository.full_name`，例如
   `http://127.0.0.1:3000/admin/fastarch.git` 对应 `admin/fastarch`；
5. 分支过滤、版本策略、目标环境仍按流水线配置生效。

网络前提：Gitea 容器要能访问 cd-service。gateway 默认已监听 `0.0.0.0:8085`，
WSL 容器使用 Windows 的 WSL 虚拟网卡地址即可，例如本机当前的
`http://172.28.16.1:8085/api/webhooks/git/<pipeline-code>`；WSL 重启后该地址可能变化，
用 `Get-NetIPAddress -InterfaceAlias 'vEthernet (WSL (Hyper-V firewall))'` 重新确认。
Windows 防火墙关闭时 `0.0.0.0` 也会对 WLAN 暴露，生产/共享网络应加防火墙规则或改回
`127.0.0.1`。

Gitea 手动验证（PowerShell，裸 hex 签名）：

```powershell
$secret = "<pipeline 的 webhook_secret>"
$body = '{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"admin/fastarch"}}'
$mac = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes($secret))
$sig = [BitConverter]::ToString($mac.ComputeHash([Text.Encoding]::UTF8.GetBytes($body))).Replace('-','').ToLower()
curl.exe -i -X POST -H "X-Gitea-Event: push" -H "X-Gitea-Signature: $sig" `
  -H "Content-Type: application/json" --data $body `
  http://127.0.0.1:8085/api/webhooks/git/<pipeline-code>
```

返回 `202 {"status":"accepted","run_id":...}`；仓库/分支不匹配返回 `ignored`；
签名错误返回 401，事件类型不支持返回 400 `bad_payload`。

手动验证（PowerShell，GitHub 签名）：

```powershell
$secret = "<上一步查到的 webhook_secret>"
$body = '{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}'
$mac = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes($secret))
$sig = "sha256=" + [BitConverter]::ToString($mac.ComputeHash([Text.Encoding]::UTF8.GetBytes($body))).Replace('-','').ToLower()
curl.exe -i -X POST -H "X-GitHub-Event: push" -H "X-Hub-Signature-256: $sig" `
  -H "Content-Type: application/json" --data $body `
  http://127.0.0.1:8085/api/webhooks/git/demo-web
```

返回 `202 {"status":"accepted","run_id":...}`；错分支/错仓库返回 `ignored`；坏签名返回 401。
每次调用都写入 `t_webhook_event`，`/cd/releases` 页展示最近 20 条审计。

## 权限码（IAM 应用 `cd`）

发布链路共 8 个权限码（`000024_cd_release.up.sql` 与 `000025_cd_pipeline.up.sql`，
已绑定 `cd_admin`）：

| 权限码 | 覆盖接口 |
| --- | --- |
| `cd.release.list` | 流水线 / 环境 / 运行列表 / 发布总览 |
| `cd.release.get` | 运行详情与日志 |
| `cd.release.create` | 发起发布 |
| `cd.release.approve` | 通过审批 |
| `cd.release.reject` | 拒绝审批 |
| `cd.release.rollback` | 环境回滚 |
| `cd.webhook.list` | Webhook 审计列表 |
| `cd.pipeline.manage` | 新建 / 更新 / 停用流水线 |

未登录 / 无权限统一由 IAM 判权拦截器拒绝（fail-closed）；不再有 Basic 兜底、`cicd_session`
Cookie、CSRF、审批人白名单，操作者与审批人取 IAM 用户名。

## API（grpc-gateway，网关 8085）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活探针，免鉴权，返回 `ok` |
| POST | `/api/webhooks/git/{code}` | GitHub/GitLab/Gitea Webhook，独立验签（非 gRPC） |
| GET | `/cd/pipelines` | 流水线列表（含 Webhook 触发配置，密钥不下发） |
| POST | `/cd/pipelines` | 新建流水线（body 为完整配置） |
| PUT | `/cd/pipelines/{code}` | 更新流水线（code 不可改；secret 留空保留） |
| POST | `/cd/pipelines/{code}/disable` | 停用流水线（保留历史审计） |
| GET | `/cd/environments` | 环境及当前/上一版本 |
| GET | `/cd/runs?limit=` | 运行记录 |
| POST | `/cd/runs` | 发起发布 `{pipeline,environment,version}` |
| GET | `/cd/runs/{id}` | 运行详情（含 `stages` 阶段时间线、阶段产出 `outputsJson`、`artifacts` 产物台账、阶段日志与审批） |
| POST | `/cd/runs/{id}/approve` | 批准，body `{"comment":"…"}` |
| POST | `/cd/runs/{id}/reject` | 拒绝，body `{"comment":"…"}` |
| POST | `/cd/environments/{code}/rollback` | 回滚到上一版本 |
| GET | `/cd/webhook-events?limit=` | Webhook 审计记录 |
| GET | `/cd/release-overview` | 流水线/环境/待审批/运行计数 |
| GET | `/cd/git/repos?query=&limit=` | 当前 Git Token 可见仓库（最多 500） |
| GET | `/cd/git/branches?repository=&query=&limit=` | 指定仓库的分支；GitHub API / `git ls-remote` |

错误由 gRPC 状态码经网关映射：`400` 参数/版本非法，`401` 未认证/签名错误，
`403` 无权限，`404` 资源不存在，`409`/`412` 环境有进行中的发布或状态冲突，
`413` Webhook body 超 1MB，`500` 内部错误。

## 状态机

```
pending → running(checkout → build → push) → [prod: awaiting_approval] → deploy → verify → succeeded
                                             ↘ rejected
任意阶段失败 → failed（部署/校验失败时自动尝试回退上一版本，成功则环境为 degraded）
rollback = 新的一条 kind=rollback 记录，只做 deploy/verify
```

`push` 阶段没配镜像仓库（`control.registry.url` 为空）时记 `skipped`，时间线仍然完整；
`checkout` 失败直接终止，`build`/`push` 失败不再进入部署。

同一环境同一时刻只允许一条进行中的运行（进程内互斥锁 + DB 活跃检查，冲突返回 409）。
`serve` / `grpc` 启动时会把遗留的 `pending/running/awaiting_approval` 运行标记为 `failed`，
错误信息为 `interrupted by platform restart`，并把仍为 `running` 的阶段置为 `failed`；
仅承接 Webhook 的网关进程使用 `release.NewManagerQuiet`，不会误伤在途运行。
`t_run_stage.status` 取值 `pending/running/succeeded/failed/skipped`，`run.stage` 只是摘要。

## 阶段拆分与产物台账

一次发布不再是「一个 build 阶段 + 一段日志」，而是五个可独立观测的阶段，每个阶段
既有自己的日志切片，也有结构化产出：

| seq | 阶段 | 做什么 | `outputs_json` 关键字段 |
| --- | --- | --- | --- |
| 1 | `checkout` | 浅克隆仓库、checkout 到触发分支的确定提交 | `repo` `ref` `commit` |
| 2 | `build` | `docker build` 构建镜像，打 `sha-<commit>` 与 `版本` 标签 | `image` `version` `build_context` |
| 3 | `push` | 推镜像到 Harbor，再取 digest 与体积 | `image` `digest` `size_bytes` |
| 4 | `deploy` | 渲染并 apply Deployment/Service/Ingress | `namespace` `workload` `replicas` `ingress_host` |
| 5 | `verify` | 集群内 GET `/healthz` | `url` `ok` |

阶段表 `t_run_stage` 有两个新列：`seq`（`COALESCE(MAX(seq),0)+1` 递增，控制台按它排序）
和 `outputs_json`（上面那些字段，控制台直接渲染成阶段注释，不用点开日志）。

产物单独落在 `t_artifact`，一次运行登记四类凭据：

| kind | name | ref 示例 |
| --- | --- | --- |
| `commit` | 分支名（`main`） | 完整 commit SHA |
| `image` | `image` | `172.17.0.1:5000/fastarch/fastarch:sha-120090f`，附 `digest`、`size_bytes` |
| `deployment` | 工作负载名 | `fastarch-dev/cicd-fastarch-pipline-dev` |
| `endpoint` | `health` | 集群内健康检查 URL |

写入用 `ON CONFLICT (run_id, kind, name)` 的 upsert：`build` 阶段先记镜像地址，`push`
阶段回填 digest 与体积，同一条记录不会重复。控制台「发布记录 → 详情」按
「执行阶段（含产出摘要）+ 产物（可复制引用）」两块展示。digest 取自镜像仓库
`HEAD /v2/<repo>/manifests/<tag>` 的 `Docker-Content-Digest`，取不到只告警、不影响发布。

迁移编号：`000010_run_artifacts.sql` 会给 `t_run_stage` 加 `seq`/`outputs_json` 并建
`t_artifact`，`serve`/`grpc` 启动时自动执行。

## 目录

```
cd-service/
├── main.go                 进程入口（转 cmd.Execute）
├── cmd/root.go             cobra：serve/grpc/http 子命令与依赖装配
├── conf/                   配置加载与 config.yaml
├── pkg/model/              8 张表：流水线/环境/运行/运行阶段/发布指针/审批/Webhook 审计/产物
├── pkg/migrate/            内嵌 SQL 迁移与演示种子（含 000005 管控面、000006 发布菜单、000007 阶段表、000010 阶段产出与产物台账）
├── pkg/runner/             Runner 接口 + Docker/wslc 两种实现（build/deploy/verify/stop）
├── pkg/source/             Git 源码获取：URL 归一化、Token、浅克隆、精确提交 checkout
├── pkg/gitprovider/        GitHub/Gitea 仓库与分支 API + `git ls-remote` 分支兜底
├── pkg/release/            发布状态机、审批、回滚、并发控制、失败恢复、阶段写入
├── pkg/gitwebhook/         GitHub/GitLab/Gitea 验签、payload 解析、分支/仓库匹配
├── pkg/runtime/docker/     Docker Engine HTTP 客户端（日志解复用/exec/tar 构建）
├── pkg/runtime/k8s/        client-go 适配层（工作负载/Pod/日志/SPDY exec）
├── pkg/control/            发布/容器/集群服务实现、方法权限映射、菜单字典钩子
├── server/control.go       管控面 gRPC/gateway 装配与流式判权拦截器
├── server/webhook.go       网关上的 Git Webhook 接收器（验签 + 审计 + 触发）
└── examples/demo-web/      演示站点（nginx:alpine，构建时注入版本号）
```

## 发布到 Kubernetes（工作负载页 + 统一入口）

`runtime.cli: k8s` 时发布链路是：**Docker 构建镜像 → 灌进 kind 节点 → apply
Deployment/Service/Ingress → 经统一入口做健康校验**。镜像仍在 Docker 镜像库，
工作负载落在 `fastarch-<环境>` 命名空间，控制台「工作负载」页因此能看到 Deployment/Pod。

每个流水线占一个入口域名，由流水线 code 自动生成：

```
http://<pipeline-code>.<control.ingress_domain>:<control.ingress_port>/
例：http://fastarch-pipline.fastarch.local:18080/
```

一次性的环境准备（本机 kind）：

```bash
# 1. ingress-nginx（kind 专用清单，节点里用 hostPort 80/443）
kubectl apply -f https://raw.githubusercontent.com/kubernetes/ingress-nginx/main/deploy/static/provider/kind/deploy.yaml
# 镜像拉不动时用国内源，再直接灌进节点（kind load docker-image 在多架构清单会报
# content digest not found，用 docker save | ctr import 更稳）
docker pull m.daocloud.io/registry.k8s.io/ingress-nginx/controller:v1.15.1
docker tag  m.daocloud.io/registry.k8s.io/ingress-nginx/controller:v1.15.1 registry.k8s.io/ingress-nginx/controller:v1.15.1
docker save registry.k8s.io/ingress-nginx/controller:v1.15.1 | docker exec -i dev-control-plane ctr -n k8s.io images import -

# 2. 入口端口：kind 集群配置里把节点 80 直接映射到宿主 18080
#    （D:\wsl\k8s-kind\kind-config.yaml 的 extraPortMappings，宿主端口必须避开
#    Windows 保留段，`netsh int ipv4 show excludedportrange protocol=tcp` 里
#    8051–8150 / 13169–13268 等都不能用，所以不用 8080 而用 18080）
#    端口映射是节点容器的创建参数，改完要 kind delete + create 重建集群
```

浏览器需要一条 hosts（hosts 不支持通配，新流水线加一条；用管理员 PowerShell 执行）：

```powershell
Add-Content "$env:windir\System32\drivers\etc\hosts" "127.0.0.1 fastarch-pipline.fastarch.local"
```

不想改 hosts 时，接口层可以用 Host 头直达，功能等价：

```powershell
curl.exe -H "Host: fastarch-pipline.fastarch.local" http://127.0.0.1:18080/version
```

配置项（`conf/config.yaml`）：

| 键 | 说明 |
| --- | --- |
| `runtime.cli` | `k8s` 发布成 Deployment；`docker` 发布成容器；`wslc` 为旧载体 |
| `control.ingress_domain` | 入口域名后缀，默认 `fastarch.local` |
| `control.ingress_port` | 入口端口，本机用 `18080`（= kind 节点 80 的宿主映射，无额外转发层） |
| `control.kind_node` | kind 节点容器名，非空时发布前把镜像 `docker save \| ctr import` 灌进节点 |
| `control.wsl_distro` | WSL 发行版名：服务在 Windows 宿主上时填（经 `wsl` 进 WSL 执行）；**服务在集群内时留空**，直接在本容器执行 |
| `control.verify_in_cluster` | `true` 时健康检查直连 `<工作负载>.<命名空间>.svc.cluster.local:<container_port>`，不再绕宿主入口 |

发布日志里能看到 `[deploy] 导入镜像到节点 …`、`[deploy] 入口 http://<host>:<port>/`，
健康校验在宿主形态走 `[verify] GET http://127.0.0.1:<ingress_port><health_path>` + Host 头，
在集群形态走 `[verify] GET http://<workload>.<ns>.svc.cluster.local:<port><health_path>`。
回滚与失败自动恢复同样走 `Deploy`，只是换成上一版镜像，Deployment 会滚动更新。

## 期望状态与 YAML 对照（谁说了算）

原先副本数在代码里写死 1、端口只存在于流水线里，集群里到底跑成什么样只能 `kubectl get -o yaml`
自己看。现在把「通用配置」收进 cd 的库，K8s 清单由它渲染，集群里的真实对象则回读对照。

**职责划分（两档）**

| 对象 | 期望状态 | 谁 apply |
| --- | --- | --- |
| 平台自身 6 个服务（console/cd/iam/sender/flow/home） | 只登记（`source=platform`） | 仍走 `kubectl apply`，避免 cd 托管自己造成自举问题 |
| 流水线发布的应用（`cicd-<pipeline>-<env>`） | 发布时 upsert（`source=pipeline`） | cd 自己 apply |

**表 `t_workload_spec`（迁移 `000009_workload_spec.sql`）**

| 列 | 说明 |
| --- | --- |
| `namespace` + `name` | 唯一键，一行一个工作负载 |
| `image` / `replicas` | 期望镜像与副本数（发布时按流水线写入，`replicas` 默认 1） |
| `container_port` / `service_port` | 主容器端口与 Service 端口，探针和 Ingress 回源都用它 |
| `health_path` | 就绪探针路径，空表示不配探针 |
| `ingress_host` | 入口域名，空表示不建 Ingress |
| `image_pull_secret` | 私有仓库拉取凭据 Secret 名 |
| `source` | `platform`（只登记）/ `pipeline`（cd 发布） |

写入时机只有两处：迁移里的 seed（6 个平台服务），以及 `release.Manager.recordWorkloadSpec`
在每次发布 deploy 阶段前 upsert 一行。集群里的对象从不落库。

**对照接口**

```
GET /cd/clusters/{cluster}/namespaces/{ns}/workloads/{name}/manifest?kind=deployment
```

返回 `desiredYaml`（按 spec 渲染的 Deployment+Service[+Ingress]，与真正 apply 的是同一套
`buildDeployment/buildService/buildIngress`，不会出现「预览和实际不一致」）、`actualYaml`
（K8s API 回读，已剔除 `managedFields`）、`specFound`、`desiredReplicas`、`containerPort`、
`image`、`source`。没登记的对象只返回 `actualYaml`（`specFound=false`），不会伪造期望值。

控制台「工作负载」页每行多了「清单」按钮，抽屉里是 **期望 YAML / 实际 YAML / 差异** 三个 tab，
差异是逐行计数做差集（忽略顺序），集群注入的 `uid/resourceVersion` 之类会出现在「只在实际」侧，属正常噪声。

**编辑入口**

```
GET /cd/clusters/{cluster}/namespaces/{ns}/workloads/{name}/spec   # 权限 cd.workload.list
PUT /cd/clusters/{cluster}/namespaces/{ns}/workloads/{name}/spec   # 权限 cd.workload.spec.update
```

控制台「清单」抽屉右上角有「编辑期望状态」：镜像、副本数、容器端口、Service 端口、健康检查路径、
入口域名、拉取 Secret、环境变量（JSON）、资源配额（JSON）、额外标签（JSON）。保存只写库，
立刻影响「期望 YAML」与差异对比，**不会**直接 apply 集群：

- `source=platform`（平台服务）：需要自己 `kubectl apply` 落盘，cd 不托管自己；
- `source=pipeline`（流水线应用）：下次发布时按新配置渲染，`DeployApp` 会带上副本数、环境变量
  （与 `APP_VERSION` 一起）、`resources.requests/limits` 和额外标签。

入库前校验：副本数 1~200、端口 1~65535、健康检查路径以 `/` 开头、入口域名不带协议/路径、
三个 JSON 字段必须是合法结构（env/labels 为扁平 map，resources 只接受 requests/limits）。
流水线发布时**只覆盖镜像与流水线带来的字段**，手工改过的副本数/环境变量/资源配额/标签会保留，
不会因为跑一次流水线被重置。

**语义变化**：`DeployApp` 现在以 spec 为准设置副本数，手工 `kubectl scale` 出来的副本数在下一次发布时会被拉回期望值。

**踩过的坑**：迁移执行器 `splitStatements` 原来把「以 `--` 开头的片段」整段丢弃，于是「文件头注释 + CREATE TABLE」
会被整条跳过——版本号记上了、表却没建。现在只剥掉语句前的注释行（`stripLeadingComments`），并有单测覆盖。

## 把 cd-service 自己搬进集群（docker.sock 方案）

宿主形态下 webhook 是「Gitea → `172.28.16.1:18085`」，cd-service 作为 Windows 进程
在集群外遥控。搬进集群后整条链路（webhook、`/cd` 接口）都在集群网络里跑：

```text
Gitea 容器 → http://172.17.0.1:18080/api/webhooks/git/<pipeline>
          → kind 节点 80 → ingress-nginx → 按 path `/api/webhooks/` → Service cd:8085 → Pod
控制台 nginx → /cd/ → http://cd.fastarch-platform.svc.cluster.local:8085
```

**为什么必须挂宿主 docker socket**：kind 节点里只有 containerd，**没有 dockerd、也没有
docker CLI**，而节点的 containerd socket 在节点容器的 `/run` 下、宿主文件系统看不到。
所以集群里既构建不了镜像，也没法把镜像灌进节点。做法是：

```text
WSL dockerd 的 /var/run/docker.sock
  → kind-config 的 extraMounts 挂进节点容器
  → cd Pod 再 hostPath 二次挂进 /var/run/docker.sock
  → Pod 里 docker CLI 既能 build，也能 `docker exec dev-control-plane ctr import`
```

一条 socket 解决三件事：构建、镜像入库、镜像灌进节点（节点容器本身也是这个 dockerd 管的）。

部署步骤：

```powershell
# 1. 集群侧要有一份 socket 挂载（kind-config extraMounts，改完需重建集群）
#    D:\wsl\k8s-kind\kind-config.yaml → extraMounts 含 /var/run/docker.sock

# 2. 镜像：交叉编译 + 打镜像 + 灌进节点（Pod 自己也从这个镜像起，先灌再 apply）
cd cd-service
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o bin/cd-service-linux .
docker build -t airepo/fastarch-cd:1 .
docker save airepo/fastarch-cd:1 | docker exec -i dev-control-plane ctr -n k8s.io images import -

# 3. 口令/token 走 Secret（不进仓库）
kubectl -n fastarch-platform create secret generic cd-secrets `
  --from-literal=MYSQL_PASSWORD=<db 口令> --from-literal=CD_GIT_TOKEN=<gitea 只读 token>

# 4. 配置 + 工作负载（SA/ClusterRole/Deployment/Service/Ingress）
kubectl apply -f deploy\cd-config.yaml -f deploy\cd-app.yaml

# 5. 宿主进程下线，webhook 指向集群入口
Stop-Process -Name cd-service -Force
```

必须同步改的外部项：

| 项 | 值 | 原因 |
| --- | --- | --- |
| Gitea hook URL | `http://172.17.0.1:18080/api/webhooks/git/fastarch-pipline` | 经 ingress 进集群；`172.17.0.1` 是 WSL 的 docker0 网关（Gitea 容器可达），**不能写 `127.0.0.1`** |
| Gitea compose 端口 | `3000:3000`（原来 `127.0.0.1:3000:3000`） | Pod 要能 clone 仓库、调 API |
| 流水线 `repo_url` | `http://172.17.0.1:3000/admin/fastarch.git` | Pod 里 `127.0.0.1` 是它自己 |
| 流水线 `build_context` | `cd-service/examples/demo-web` | 容器是 Linux，反斜杠路径不认 |
| IAM `grpc.addr` | `0.0.0.0` | Pod 经 `172.28.16.1:9090` 判权，绑回环到不了 |
| MySQL 账号 | 需有 `'root'@'%'`（或等价远端账号） | 否则报 `Access denied for user 'root'@'<WSL-IP>'` |
| 控制台 `nginx.conf` 的 `/cd/` | `http://cd.fastarch-platform.svc.cluster.local:8085` | 改完要重打 console 镜像 |

安全边界：Pod 挂 `docker.sock` 等于容器内拿到 WSL 宿主 root，仅适用于本机开发/
单机演示；正式环境应改成集群内 registry + kaniko/BuildKit，让镜像直接 push/pull。

## 本机一体化入口（控制台 + 应用同一个 18080）

控制台不再是 vite dev server，而是**静态产物 + nginx 打成镜像**，作为一个普通
Deployment 跑在集群里；nginx 负责托管 SPA 并反代各服务 API。两条域名各走各的后端：

| 入口 | 去处 |
| --- | --- |
| `http://console.fastarch.local:18080/` | Deployment `fastarch-platform/console`（nginx 托管 dist，反代 API） |
| `http://<pipeline-code>.fastarch.local:18080/` | 该流水线发布出来的应用（Deployment） |

控制台 nginx 里 `/cd/` 既是页面路由前缀也是 cd-service API 前缀，靠 `Accept` 区分：
浏览器地址栏直访（含 `text/html`）回退 `index.html` 交给前端路由，XHR/fetch 才反代到
网关；否则刷新 `/cd/releases` 这类深链会拿到网关的 `404 Not Found`。

启动顺序（本机）：

```powershell
# 0. 基础依赖（WSL docker）：MySQL + Redis，数据与配置都 bind mount 在 ~/fastarch-data
#    编排文件在 deploy/deps/docker-compose.yml（细节见其中的注释）
wsl -e sh -lc 'cd ~/fastarch-data && docker compose up -d'

# 0.5 镜像仓库 Harbor：先 log 再全部（顺序错了其余组件会因日志驱动连不上而退出）
wsl -e sh -lc 'cd ~/harbor-install/harbor && docker compose up -d log && sleep 10 && docker compose up -d'

# 1. IAM 镜像：集群内跑，grpc 9090（供 cd 判权）+ http 18081（供 console 反代）
cd iam-service
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o bin/iam-service-linux .
docker build -t airepo/fastarch-iam:1 .
docker save airepo/fastarch-iam:1 | docker exec -i dev-control-plane ctr -n k8s.io images import -

# 2. 控制台镜像：先出静态产物，再打 nginx 镜像（不再跑 dev server）
cd ..\frontend-service\admin-web
npm ci; npm run build
docker build -t airepo/fastarch-console:1 .
docker save airepo/fastarch-console:1 | docker exec -i dev-control-plane ctr -n k8s.io images import -

# 3. cd-service 镜像（集群内跑构建与发布，见上一节）
cd ..\..\cd-service
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o bin/cd-service-linux .
docker build -t airepo/fastarch-cd:1 .
docker save airepo/fastarch-cd:1 | docker exec -i dev-control-plane ctr -n k8s.io images import -

# 3b. sender / flow / home：三个业务后端，同构（一个 Pod 双容器 grpc+http）
foreach ($s in "sender","flow","home") {
  cd "..\$s-service"
  $env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o "bin/$s-service-linux" .
  docker build -t "airepo/fastarch-$s:1" .
  docker save "airepo/fastarch-$s:1" | docker exec -i dev-control-plane ctr -n k8s.io images import -
}

# 4. 密钥 + 部署（Namespace 由 console-app.yaml 建）
kubectl --context kind-dev apply -f deploy\console-app.yaml
kubectl --context kind-dev -n fastarch-platform create secret generic iam-secrets `
  --from-literal=MYSQL_PASSWORD=<db 口令> --from-literal=FA_JWT_SECRET=<32 字节> `
  --from-literal=IAM_CREDENTIAL_ENCRYPT_KEY=<32 字节> --dry-run=client -o yaml | kubectl apply -f -
kubectl --context kind-dev -n fastarch-platform create secret generic cd-secrets `
  --from-literal=MYSQL_PASSWORD=<db 口令> --from-literal=CD_GIT_TOKEN=<gitea token> `
  --from-literal=HARBOR_USER='<robot$fastarch+cd>' --from-literal=HARBOR_PASSWORD=<robot 口令> `
  --dry-run=client -o yaml | kubectl apply -f -
kubectl --context kind-dev apply -f deploy\iam-config.yaml -f deploy\iam-app.yaml `
  -f deploy\cd-config.yaml -f deploy\cd-app.yaml `
  -f deploy\sender-app.yaml -f deploy\flow-app.yaml -f deploy\home-app.yaml
```

nginx 侧的反代上游集中在 `frontend-service/admin-web/nginx.conf`：IAM、cd、sender、
flow、home 全部在集群里，一律走 Service DNS（`<svc>.fastarch-platform.svc.cluster.local`），
不再出现 Windows 宿主 IP。前端只在本地开发时才用 `npm run dev`，那时用 `IAM_BASE`
覆盖 IAM 地址（默认仍是 8080）。

**改完 nginx.conf 必须重打控制台镜像**：这份配置是 `COPY` 进镜像的，不是挂载的，
`kubectl rollout restart` 不会带上新配置。

## 基础依赖容器化（MySQL / Redis）

Windows 上的 MySQL 已经整库迁到 WSL 的容器里，数据和配置都不在容器可写层：

```text
~/fastarch-data/
├── docker-compose.yml        # 编排（仓库副本：deploy/deps/docker-compose.yml）
├── mysql/
│   ├── data/                 # InnoDB 数据文件（属主必须是容器里的 mysql=999）
│   ├── conf/my.cnf           # 挂到 /etc/mysql/conf.d/fastarch.cnf（只读）
│   └── backup/dump-all.sql   # 迁移时的全量 dump，留作回滚
└── redis/                    # AOF + RDB
```

迁移与回滚：

```bash
# 迁出（Windows mysql 客户端）
mysqldump -h127.0.0.1 -uroot -p --databases cd_dev fastarch_dev flow_dev home_dev sender_dev \
  --single-transaction --routines --triggers --set-gtid-purged=OFF > dump-all.sql

# 迁入（容器）
docker exec -i fastarch-mysql mysql -uroot -p < ~/fastarch-data/mysql/backup/dump-all.sql

# 回滚就是把消费方指回 Windows：win 上 `net start MySQL80`，再把 deploy/*.yaml 的连接串改回 172.28.16.1
```

两个坑已经写进注释：

1. **datadir 属主**：容器里 mysql 是 uid 999，`chown` 成普通用户会报
   `Failed to create schema directory (errno: 13)`，必须 `wsl -u root chown -R 999:999 .../mysql/data`。
2. **别写 `log-error = /dev/stderr`**：mysqld 会拼成 `/dev/stderr.err` 并因权限退出，
   容器里错误日志本来就在 `docker logs`。

第三个坑是 Redis 的（同一个根因）：`~/fastarch-data/redis` 若是宿主用户（uid 1000）建的，
Redis 容器（uid 999）写不了 RDB，日志刷 `Failed opening the temp RDB file ... Permission denied`，
客户端侧表现为 **登录直接 500**，错误信息是
`MISCONF Redis is configured to save RDB snapshots...stop-writes-on-bgsave-error`。
修法（不用 sudo 也能改，借 docker 的 root 身份）：

```bash
docker stop fastarch-redis
docker run --rm -v /home/<user>/fastarch-data/redis:/data alpine chown -R 999:999 /data
docker start fastarch-redis
docker exec fastarch-redis redis-cli set fa:selftest 1 && docker exec fastarch-redis redis-cli bgsave   # 验证
```

Pod 访问这两个依赖走 `172.17.0.1`（WSL 的 docker0 网关），不是 `127.0.0.1`。

## 镜像仓库（Harbor）

镜像有了唯一地址，才能谈回滚、留存和多节点；`ctr import` 那套只适合单机演示。

```text
版本        Harbor v2.15.5（含 Trivy 扫描），HTTP 单机
地址        http://172.17.0.1:5000     Pod / kind 节点用这个
            http://127.0.0.1:5000     Windows 浏览器用这个（WSL 端口转发）
安装目录    ~/harbor-install/harbor   （compose + harbor.yml，仓库副本 deploy/deps/harbor.yml）
数据目录    ~/fastarch-data/harbor    （database / redis / registry / job_logs / secret / log，全部 bind mount）
项目        fastarch（私有）
推送账号    robot$fastarch+cd，口令在 ~/harbor-robot.txt（不入仓）；集群里对应 Secret harbor-pull
管理账号    admin，口令保存在本机私密文件（不入仓；曾入仓的旧口令已废弃，生产必须轮换）
```

**三处信任配置**，缺一处就 push 不上去或节点拉不下来：

1. **WSL 的 dockerd**（谁 push 谁要认 HTTP 仓库）：`/etc/docker/daemon.json` 加
   `"insecure-registries": ["172.17.0.1:5000"]`，然后 `wsl -u root systemctl restart docker`。
   注意重启 dockerd 会把所有容器停掉再拉起，kind 节点也在其中。
2. **kind 节点的 containerd**（谁拉谁要认 HTTP 仓库）：放一份 hosts.toml
   到 `<certs.d>/172.17.0.1:5000/hosts.toml`，内容 `server = "http://172.17.0.1:5000"`。
   `certs.d` 必须在 **Linux 文件系统** 上（如 `/home/<user>/kind-certs.d`）：目录名带冒号，
   Windows 盘建不出来。kind-config 的写法见 `D:\wsl\k8s-kind\kind-config.yaml`：
   `extraMounts` 把该目录挂到 `/var/lib/containerd/certs.d`，`containerdConfigPatches` 里
   `config_path = "/var/lib/containerd/certs.d"`。
3. **命名空间拉取凭据**：项目是私有的，给 `default` ServiceAccount 挂 imagePullSecrets，
   这样该命名空间里所有 Pod（含流水线发布出来的应用）都能拉：

```bash
U=$(sed -n 1p ~/harbor-robot.txt); P=$(sed -n 2p ~/harbor-robot.txt)
for ns in default fastarch-dev fastarch-platform; do
  kubectl -n $ns create secret docker-registry harbor-pull \
    --docker-server=172.17.0.1:5000 --docker-username="$U" --docker-password="$P" \
    --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n $ns patch serviceaccount default -p '{"imagePullSecrets":[{"name":"harbor-pull"}]}'
done
```

**安装时踩的三个坑**（都已在当前环境修好）：

1. `prepare` 容器把 `common/config/**` 生成成 `root:root 0640`，而 `nginx` / `registry` 容器以
   非 root 运行，起来就 `open() "/etc/nginx/nginx.conf" failed (13: Permission denied)`。
   修：`chmod -R a+rX common/config`（`install.sh` 的第 4 步会因 compose 读不了 env_file 先报
   `permission denied`，可以 `chown` 后直接 `docker compose up -d`）。
2. **harbor-log 必须最先健康**：其它组件的 logging driver 全指向 `127.0.0.1:1514`，
   `harbor-log` 没起来时它们会 `Exit 128` + `failed to initialize logging driver`。
   顺序是 `docker compose up -d log` → 等 healthy → `docker compose up -d`。
3. `harbor.yml` 里 **https 段必须注释掉**（本机没证书）；`data_volume` 指向
   `~/fastarch-data/harbor`，`log.local.location` 也要跟着改到该目录下。

**验证**：

```bash
curl -s http://172.17.0.1:5000/api/v2.0/health          # 8 个组件全 healthy
docker tag alpine:latest 172.17.0.1:5000/fastarch/probe:1
docker login 172.17.0.1:5000 -u 'robot$fastarch+cd' -p <token> && docker push 172.17.0.1:5000/fastarch/probe:1
kubectl run probe --image=172.17.0.1:5000/fastarch/probe:1 --restart=Never -- sleep 10 && kubectl get pod probe   # Completed = 节点能拉
```

**当前限制**：HTTP、单机、无 HA、无复制作业；生产是 Harbor HA（或云厂商 ACR/ECR）+ TLS +
远程复制 + 保留策略，仓库地址与凭据换成配置项，代码不用改。

### 发布链路怎么用仓库

配了 `control.registry.url` 后，一次发布是「构建 → push → 节点自己拉」：

| 环节 | 行为 | 日志里能看到的证据 |
| --- | --- | --- |
| build | `docker build -t <registry>/<project>/<repo>:<version>`，随后 Engine `POST /images/{name}/push` 推送 | `[push] docker push 172.17.0.1:5000/fastarch/fastarch:sha-xxx`、`[push] 已推送到仓库` |
| deploy | 只 apply Deployment/Service/Ingress，**不再**`docker save \| ctr import` | `[deploy] apply fastarch-dev/cicd-xxx ← 172.17.0.1:5000/...` |
| verify | 直连 `<工作负载>.<命名空间>.svc.cluster.local:<port><health_path>` | `[verify] 健康检查通过` |

镜像名规则：`<registry.url>/<registry.project>/<pipeline.image 最后一段>:<version>`，
例如流水线 `image=airepo/fastarch` → `172.17.0.1:5000/fastarch/fastarch:sha-120090f`。
老配置不用改 `image` 字段，只取末段仓库名。

凭据与安全：`control.registry.username/password` 留空时读 `HARBOR_USER` / `HARBOR_PASSWORD`
（`cd-secrets` 注入）。推送走 Engine 的 `X-Registry-Auth` 请求头，**不需要**在容器里
`docker login`，也不会在 Pod 里落 `~/.docker/config.json`。

拉取侧：发布出的工作负载带 `imagePullSecrets: [harbor-pull]`（`control.registry.pull_secret`），
该 Secret 要在目标命名空间存在；新建环境时必须先建这个 Secret，否则 Pod `ImagePullBackOff`。

`control.kind_node` 只在**没配**仓库时生效（那时才需要灌节点）。因此：
不再绑定 `dev-control-plane` 这个节点名，多节点/换集群都不用改代码；
回到老路径只要把 `control.registry.url` 置空。

回滚现在有意义了：历史版本的镜像留在 Harbor 里，回滚只是把 Deployment 指回旧 tag。


hosts（管理员 PowerShell，一条一次）：

```powershell
Add-Content "$env:windir\System32\drivers\etc\hosts" "127.0.0.1 console.fastarch.local"
Add-Content "$env:windir\System32\drivers\etc\hosts" "127.0.0.1 fastarch-pipline.fastarch.local"
```

## 常见故障

| 现象 | 排查 |
| --- | --- |
| 启动报 `dial tcp 127.0.0.1:3306` | MySQL 未启动或 DSN 账号密码不对，检查 `conf/config.yaml` |
| 发布卡在 build | `runtime.cli: docker` 时确认 `control.docker_host`（如 `tcp://127.0.0.1:2375`）可连、`runtime.cli: wslc` 时确认 `wslc images` 正常；镜像站 `docker.1ms.run` 是否可达 |
| `git clone` 失败 / 401 | 检查 `repo_url`、分支、代理与 `CD_GIT_TOKEN`；SSH 仓库确认当前用户 key/agent 可用 |
| 构建上下文不存在或缺 Dockerfile | `build_context` 是仓库内相对路径，确认该目录有 `Dockerfile` |
| 部署报 `WSAEADDRINUSE` | 目标端口被 Windows 保留/占用，换环境端口或清理占用进程 |
| 健康检查失败 | 运行详情里看 `[verify] GET …` 的 HTTP 状态；确认容器内 `/healthz` 可访问 |
| 409 环境有发布会话 | 等当前运行结束；若进程异常退出，重启 `serve`/`grpc` 会自动清理遗留运行 |
| Webhook 401 | 检查仓库 Secret 与 `t_pipeline.webhook_secret` 是否一致、签名头是否对应平台 |
| 集群内 Pod 报 `docker: not found` | 镜像里没装 docker CLI，或没挂 `/var/run/docker.sock`（`deploy/cd-app.yaml` 的 volume） |
| 集群内报 `permission denied /var/run/docker.sock` | kind 节点没挂宿主 socket → 检查 `kind-config.yaml` 的 extraMounts，改完要重建集群 |
| 报 `Access denied for user 'root'@'172.x.x.x'` | MySQL 缺远端账号，补 `'root'@'%'` 或改用专用账号 |
| 报 `dial tcp 172.17.0.1:3000: connection refused` | Gitea compose 只绑了 `127.0.0.1`，改成 `3000:3000` 后 `docker compose up -d` |
| 构建报上下文不存在 | Pod 是 Linux：`build_context` 必须用正斜杠，且是仓库内相对路径 |
| Pod 起来就 `home.application_id must be positive` | 配置里明明写了值：容器有 `HOME=/root`，viper 的 `AutomaticEnv` 把顶层键 `home` 抢成字符串 `/root`，整段反序列化退化成零值。`contrib/pkg/config` 已去掉 `AutomaticEnv`，别再打开 |
| 登录 500 + `MISCONF Redis ... bgsave error` | Redis 数据目录属主不是 999，RDB 写不进去（见「基础依赖容器化」第三个坑） |

## 安全说明

- 仅监听回环地址，不提供公网入口；上公网前必须加反向代理与 TLS。
- Webhook 必须验签；密钥只存库、不下发 API/页面/日志；审计只存 SHA-256 payload hash，不存原文。
- 版本号白名单正则 `^[A-Za-z0-9._-]{1,32}$`，容器名由平台拼装，命令不经 shell 解释。
- 镜像与容器操作：`runtime.cli: docker` 走 Docker Engine HTTP API（tar 由进程内打包，不经 shell）；`wslc` 走子进程且参数以数组传递，均不拼接 shell 命令。

## 容器 / Kubernetes 管控面

同一个二进制还提供面向宿主运行时的管控面：
`idl/proto/cd` 定义契约 → gRPC 服务 + grpc-gateway → admin-web `/cd` 控制台。
判权统一走 IAM 权限码（应用 `cd`，迁移 `000023_cd.up.sql`），菜单/字典落 cd 库
（`000005_control.sql`）。

- 进程形态：`cd-service serve` 一次拉起两个监听；也可 `grpc` / `http` 单独起
  （拆分仅用于调试：发布执行的环境互斥锁在进程内，发起与审批应落在同一 `serve` 进程）
  - gRPC：宿主形态 `127.0.0.1:9094`；集群形态 `0.0.0.0:9094`（Service `cd:9094`）
  - gateway（前端与 Webhook 都走这里）：默认 `0.0.0.0:8085`（让 WSL 容器能回调 Webhook；仅本机使用可收紧回 `127.0.0.1:8085`）
- 运行时连接（`control` 段）
  - Docker：宿主形态 `tcp://127.0.0.1:2375`；集群形态 `unix:///var/run/docker.sock`
    （挂宿主 socket，等价于本机 root 权限，只能用于本机开发）
  - K8s：`clusters[]` 每项一份 kubeconfig；**kubeconfig 为空时回落
    `rest.InClusterConfig()`**（用 Pod 的 ServiceAccount，权限见 `deploy/cd-app.yaml`
    的 ClusterRole）
- 能力面
  - 容器：列表/详情/启停/重启/删除、日志跟随（TTY 与非 TTY 两种流）、一次性 exec
  - 镜像：列表/删除、以宿主目录为上下文的流式 `docker build`
  - 集群：集群探活与规模概览、命名空间、节点
  - 工作负载：deployment/statefulset/daemonset 列表、创建、扩缩容、滚动重启、删除
  - Pod：列表、删除、日志跟随、一次性 exec；命名空间最近事件
- 权限码与方法一一对应，见 `pkg/control/method_permissions.go`；流式方法（日志/构建）
  由自写 stream 拦截器补判权，未登记的方法一律拒绝（fail-closed）。

