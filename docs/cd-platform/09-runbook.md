# CICD 运行手册（Phase 2）

> ⚠️ **已失效，仅作历史存档**。本手册描述的是「独立控制台 8084 + Basic Auth + wslc 运行时 + 5 张表」时代的形态。cd-service 现已重构为：gRPC 9094 + gateway 8085、API 前缀 `/cd/*`、控制台并入 admin-web `/cd`（无独立登录页/Basic/`cicd_session`/`?sso=1`）、IAM 权限码判权（应用 code=`cd`、id=5）、docker/k8s 运行时、12 张表、启动需 `serve` 子命令、发布为 checkout/build/push/deploy/verify 五阶段 + 产物台账。**现行运维一律以 [cd-service/README.md](../../cd-service/README.md) 为准。**

- 版本：v1.0
- 日期：2026-11-22
- 适用对象：接手 CICD 的研发/运维工程师
- 目标：照着本手册，30 分钟内可独立完成一次 dev 发布；生产发布与回滚按第 5、6 节执行。

## 1. 系统概览

| 组件 | 说明 |
| --- | --- |
| cd-service | Go 单二进制，REST API + 内嵌控制台，监听 `127.0.0.1:8084` |
| MySQL `cd_dev` | 流水线、环境、运行、发布指针、审批 5 张表 |
| wslc | WSL2 容器 CLI，负责 build / run / stop / remove |
| demo-web | 演示流水线，nginx 静态页，构建时注入版本号 |
| dev / prod | 8088 / 8089；prod 需审批 |

关键文件：

```
D:\fastarch\cd-service\                 源码
D:\fastarch\cd-service\conf\config.yaml 配置（DSN、账号、wslc、镜像源）
D:\fastarch\.tmp\cd-service.exe         运行二进制
D:\fastarch\.tmp\logs\                  服务日志
D:\fastarch\docs\cd-platform\           全部交付文档
```

## 2. 启停

### 2.1 启动

```powershell
cd D:\fastarch
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
Start-Process -FilePath 'D:\fastarch\.tmp\cd-service.exe' `
  -ArgumentList '-c','D:\fastarch\cd-service\conf\config.yaml' `
  -WorkingDirectory 'D:\fastarch' -WindowStyle Hidden `
  -RedirectStandardOutput "D:\fastarch\.tmp\logs\cd-$stamp.out.log" `
  -RedirectStandardError  "D:\fastarch\.tmp\logs\cd-$stamp.err.log"
Start-Sleep -Seconds 2
curl.exe -s http://127.0.0.1:8084/healthz
```

看到 `ok` 即启动成功。首次启动会自动建表并写入 `demo-web` 与 dev/prod 种子。

### 2.2 停止

```powershell
$c = Get-NetTCPConnection -LocalPort 8084 -State Listen | Select-Object -First 1
Stop-Process -Id $c.OwningProcess -Force
```

停止不会停掉 dev/prod 的业务容器；如需停止容器见第 7 节。

### 2.3 登录

浏览器打开 <http://127.0.0.1:8084/>，使用 IAM 账号登录（演示账号见第 13.1 节）；本机 Basic 兜底仅用于应急。从统一控制台 `http://127.0.0.1:4173/console-select` 点「CICD 平台」时，会带 `?sso=1` 进入，CICD 用同主机 HttpOnly `authorization` Cookie 换取自己的 HttpOnly 会话，无需再次输入密码，也不会在浏览器 JS 中暴露 IAM token Cookie。

## 3. 配置说明

`conf/config.yaml`：

```yaml
database:
  dsn: "root:<password>@tcp(127.0.0.1:3306)/cd_dev?charset=utf8mb4&parseTime=True&loc=Local"
server:
  addr: "127.0.0.1"
  port: 8084
  username: "admin"
  password: "<见本地配置，勿提交>"
  work_dir: "D:\\fastarch"
runtime:
  cli: "wslc"
  registry_mirror: "docker.1ms.run"
  image_prefix: "cicd"
  base_image: "docker.1ms.run/library/nginx:alpine"
  command_timeout_seconds: 300
```

- 改配置后必须重启进程。
- 生产化时应把密码替换为环境变量/密钥管理，不把明文写进版本库。
- 镜像站固定 `docker.1ms.run`；若网络正常也可改回官方源，但本机验证以镜像站为准。

## 4. 日常 dev 发布

### 方式 A：控制台

1. 打开控制台，左侧「新建发布」；
2. 流水线选 `demo-web`，环境选「开发环境（dev）」，输入版本号（如 `1.0.2`）；
3. 点「发起发布」，页面自动打开运行详情，每 3 秒刷新日志；
4. 状态变「成功」后，访问 <http://127.0.0.1:8088/> 核对版本。

### 方式 B：API

```powershell
$auth = "admin:<password>"
curl.exe -u $auth -H "Content-Type: application/json" `
  -d '{"pipeline":"demo-web","environment":"dev","version":"1.0.2"}' `
  http://127.0.0.1:8084/api/runs
```

轮询详情：

```powershell
curl.exe -u $auth http://127.0.0.1:8084/api/runs/<id>
```

判定：`status=succeeded`、`stage=done`；若 `failed`，看 `error` 与 `log` 的最后一个阶段。

## 5. 生产发布（必须审批）

1. 发起 prod 发布（版本号与 dev 相同或更高）：

```powershell
curl.exe -u $auth -H "Content-Type: application/json" `
  -d '{"pipeline":"demo-web","environment":"prod","version":"1.0.2"}' `
  http://127.0.0.1:8084/api/runs
```

2. 运行会停在 `awaiting_approval`；此时 prod 仍是旧版本。
3. 控制台概览出现「有 1 个生产发布等待审批」；点「查看待审批」进入详情，填意见后：
   - 「批准并发布」：继续部署与验证；
   - 「拒绝」：运行变 `rejected`，prod 指针不动。
4. 批准后轮询到 `succeeded`，访问 <http://127.0.0.1:8089/> 核对版本。
5. 审批留痕可在运行详情中查看：审批人、时间、意见、结果。

API 方式：

```powershell
curl.exe -u $auth -H "Content-Type: application/json" -d '{"comment":"验证通过，同意发布"}' `
  http://127.0.0.1:8084/api/runs/<id>/approve
```

## 6. 回滚

### 6.1 环境回滚（推荐）

控制台环境卡片点「回滚」→ 二次确认「确认将「开发环境」从 X 回滚到 Y？」→ 确认。
平台会新建一条 `kind=rollback` 运行，只做 deploy + verify，不重新构建、不需要审批。

API：

```powershell
curl.exe -u $auth -X POST http://127.0.0.1:8084/api/environments/dev/rollback
curl.exe -u $auth http://127.0.0.1:8084/api/runs/<new-id>
```

成功判据：运行 `succeeded`；环境 `current` 变上一版本、`previous` 变原当前；访问地址 `/version` 回到上一版本。

### 6.2 平台进程回滚

```powershell
$c = Get-NetTCPConnection -LocalPort 8084 -State Listen | Select-Object -First 1
Stop-Process -Id $c.OwningProcess -Force
Copy-Item 'D:\fastarch\.tmp\cd-service-prev.exe' 'D:\fastarch\.tmp\cd-service.exe' -Force
# 按 2.1 启动
```

### 6.3 数据回滚

仅在数据损坏/误迁移时执行：

```powershell
$mysql = 'C:\Program Files\MySQL\MySQL Server 8.0\bin\mysql.exe'
& $mysql -uroot -p -e "DROP DATABASE IF EXISTS cd_dev; CREATE DATABASE cd_dev DEFAULT CHARSET utf8mb4;"
Get-Content 'D:\fastarch\.tmp\backup\cd_dev-20261122-030003.sql' -Raw | & $mysql -uroot -p
```

恢复后重启平台，历史运行与审批会回到备份时刻。

## 7. 容器与镜像运维

```powershell
wslc list                     # 查看 cicd-demo-web-dev / prod 是否 Up、端口映射
wslc images                   # 查看 cicd/demo-web:<version> 镜像
wslc stop cicd-demo-web-dev
wslc remove cicd-demo-web-dev
```

- 不要手工改容器名：平台按 `cicd-<pipeline>-<env>` 约定管理，改名会导致下次部署生成新容器。
- 端口冲突时平台部署会失败，错误在运行详情 `[deploy]` 段；先释放端口再重发。
- 旧镜像默认保留；磁盘紧张时按版本手工 `wslc rmi`，保留最近 2~3 个成功版本。

## 8. 数据库备份与检查

备份：

```powershell
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
& 'C:\Program Files\MySQL\MySQL Server 8.0\bin\mysqldump.exe' -uroot -p `
  --databases cd_dev --single-transaction --routines --triggers --set-gtid-purged=OFF `
  > "D:\fastarch\.tmp\backup\cd_dev-$stamp.sql"
```

检查：

```sql
select id, code, status, current_version, previous_version from cd_dev.t_environment;
select id, environment_id, version, kind, status, stage, error from cd_dev.t_run order by id desc limit 20;
select id, run_id, status, approver, decided_at, comment from cd_dev.t_approval order by id desc limit 20;
```

## 9. 常见故障

| 现象 | 排查 | 处理 |
| --- | --- | --- |
| 启动报 `dial tcp 127.0.0.1:3306` | MySQL 未起、DSN 错 | 启动 MySQL，核对 `database.dsn` |
| `/healthz` 不通 | 进程未起、端口占用 | 看 `.tmp\logs\cd-*.err.log`；`Get-NetTCPConnection -LocalPort 8084` |
| 401 需要平台账号密码 | 未带 Basic Auth / 密码不符 | 带 `-u`；核对配置或 `CD_PASSWORD` |
| 发布卡在 build | 镜像站不可达、构建上下文错 | `wslc images`、`wslc build` 手工试；确认 `work_dir` 与 build_context |
| 部署成功但页面打不开 | 端口映射/容器未 Up | `wslc list`；检查 8088/8089 占用；看 `[deploy]` 日志 |
| 健康检查 404/500 | health_path 配错、应用未就绪 | 看 `[verify] GET ...` 状态；修正 pipeline health_path 后重发 |
| 409 环境有发布会话 | 上一运行未结束/进程异常退出 | 等结束；重启平台会自动把遗留运行标 failed |
| 运行一直 pending/awaiting | 进程被杀/重启 | 重启后自动置 `failed`（`interrupted by platform restart`），重新发起 |
| 审批按钮无效 | 运行不在 `awaiting_approval` | 刷新详情，确认状态；非待审批不能批 |
| 回滚按钮灰色 | 无上一版本或环境有活跃运行 | 先完成当前运行；首次发布无上一版本不能回滚 |

## 10. 监控与巡检（每日/每周）

每日：

1. `GET /healthz` 返回 200；
2. 控制台最近运行无 `failed`；
3. `wslc list` 两个容器 Up；
4. 磁盘剩余 > 10GB，旧镜像按需清理；
5. 备份文件存在且大小合理。

每周：

1. 抽查一条运行日志，确认 build/deploy/verify 完整；
2. 抽查审批记录，确认审批人与意见落库；
3. 数据库备份恢复到临时库验证一次（可选）；
4. 清理 7 天前备份与无用镜像，保留最近成功版本。

## 11. 安全边界

- 平台仅监听 `127.0.0.1`，不要直接暴露公网；如需远程访问，加 TLS 反向代理与访问控制。
- Basic Auth 仅作本机 break-glass；日常使用 IAM 登录，审批按 `isAdmin`/`approver_usernames` 判权。生产应关闭 `iam.basic_fallback` 并开启 TLS/cookie_secure。
- 不要把 `config.yaml` 的数据库密码提交到版本库；生产用环境变量/密钥管理。
- 版本号仅允许 `[A-Za-z0-9._-]{1,32}`，不要绕过接口手工拼容器名。
- 日志可能包含构建输出，分享前先检查是否含敏感信息。

## 12. 30 分钟上手路径

1. 读第 1、2 节，启动并访问控制台（5 分钟）。
2. 按第 4 节发一次 dev `1.0.2`，看日志与页面（10 分钟）。
3. 按第 6.1 节回滚到 `1.0.0`，确认页面版本（5 分钟）。
4. 按第 5 节走一遍 prod 待审批→批准（8 分钟）。
5. 按第 9 节查一次故障表，知道日志与备份位置（2 分钟）。

## 13. Phase 2：IAM 与 Git Webhook

### 13.1 IAM 配置检查

1. IAM HTTP `127.0.0.1:8080`、gRPC `9090` 均在运行；CICD 应用在 `fastarch_dev.t_application` 中 code=`cicd`。
2. `conf/config.yaml` 的 `iam.app_id` 与 IAM 应用 id 一致；`jwt_secret` 与 IAM 共享。
3. 登录页 <http://127.0.0.1:8084/login>，演示账号 `cicd_admin / cicd-2026`。
4. 登录失败排查：
   - 401：账号/密码错误；
   - 403：账号未接入 CICD 应用，去 IAM 给用户绑定 `cicd`；
   - 502：IAM 不可达或返回凭证无效，先查 IAM 8080 日志；
   - 页面循环跳登录：Cookie 过期，清除浏览器 Cookie 重登。

### 13.2 Webhook 配置

1. 查当前密钥：`SELECT webhook_secret FROM cd_dev.t_pipeline WHERE code='demo-web';`
2. GitHub：Settings → Webhooks → Add webhook，Payload URL `http://<host>:8084/api/webhooks/git/demo-web`，
   Content-Type `application/json`，Secret 同上，事件 `push`。
3. GitLab：Settings → Webhooks，URL 同上，Secret Token 同上，Trigger `Push events`。
4. 配完点 ping/Test：应返回 `pong` 200；控制台流水线卡片出现一条 ignored 记录。
5. push `main`：应返回 202 accepted，生成 dev 运行；tag 用 tag 名作版本。
6. 密钥轮换：更新库 → 更新 Git 侧 → 用新 secret 重发 ping。

### 13.3 Phase 2 故障表

| 现象 | 排查 |
| --- | --- |
| 登录 502 | `curl.exe -i http://127.0.0.1:8080/healthz`；IAM grpc/http 是否都启动 |
| 登录 403 | IAM 用户是否绑定 `cicd` 应用；`admittedAppIds` 是否含 `1795311703273831832` |
| Cookie 写请求 403 `csrf_failed` | 浏览器是否带 `cicd_csrf`；前端是否发 `X-CSRF-Token`；清 Cookie 重登 |
| Webhook 401 | Secret 是否与库一致；GitHub 是否用 `X-Hub-Signature-256` |
| Webhook 404 `webhook_not_configured` | `t_pipeline.webhook_secret` 为空 |
| Webhook 202 ignored | 看 `reason`：`branch_mismatch` / `repo_mismatch` / `version_unavailable` / `tag_required` |
| Webhook 409 | 当前 dev 有发布在跑；等结束或查运行详情 |
| 页面看不到审批按钮 | 当前 IAM 用户不在 `iam.approver_usernames` 且非 IAM admin |

### 13.4 回滚 Phase 2

1. 停 `cd-service`；
2. 二进制换回 `D:\fastarch\.tmp\cd-service-phase1.exe`；
3. 恢复备份 `D:\fastarch\.tmp\backup\cd_dev-20261122-1000.sql`（会丢弃 Phase 2 后产生的运行/审计）；
4. 启动并验证 `/healthz` 与 Basic API。

> 只回滚代码、不回滚数据库也可运行：Phase 2 新增列有默认值，Phase 1 代码忽略它们。
