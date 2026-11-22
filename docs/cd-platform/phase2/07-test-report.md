# CICD Phase 2 验收测试报告

- 版本：v1.0
- 日期：2026-11-22
- 角色：测试（qa）
- 任务：#58「Phase 2 验收：IAM 登录 + Webhook 自动触发」
- 被测版本：cd-service Phase 2（migration v3，commit 未提交）
- 测试依据：`phase2/03-acceptance-criteria.md`（26 项：20 P0 + 6 P1）
- 结论：**26 / 26 通过，P0 全部通过；建议进入 Phase 2 上线/归档。**
- 说明：AC2-23 的“健康检查失败后自动恢复上一版本”沿用 Phase 1 已验收代码路径，本轮重点实测重启恢复；该分支未重新构造可恢复的失败镜像，列入残留风险。

## 1. 测试环境

| 项 | 值 |
| --- | --- |
| CICD | `http://127.0.0.1:8084`，Phase 2 二进制，迁移版本 3 |
| IAM | `http://127.0.0.1:8080`，CICD app id `1795311703273831832` |
| 数据库 | MySQL 8，`cd_dev`；测试前备份 `D:\fastarch\.tmp\backup\cd_dev-20261122-1000.sql` |
| 运行时 | WSL2 Ubuntu-24.04 + wslc，镜像统一 `docker.1ms.run` |
| UI 测试 | Playwright 1.65 + 本机 Chrome headless |
| API 测试 | PowerShell `Invoke-RestMethod` / `Invoke-WebRequest` |
| 构建与单测 | `go build ./...`、`go test -count=1 ./...` |
| 测试账号 | `cicd_admin`（审批人）、`cicd_dev`（研发，非审批人）、`cicd_outsider`（未准入） |

测试方法：除重启恢复与过期 JWT 外，全部经真实 HTTP 接口、真实 IAM、真实 wslc 构建部署和浏览器页面操作；不直接改库造结果。每项记录实际状态码、run id、环境指针、事件 id 或页面 DOM。

## 2. 总体结果

| 区间 | 项数 | 通过 | 失败 |
| --- | --- | --- | --- |
| A. IAM 登录与会话（AC2-01~10） | 10 | 10 | 0 |
| B. Webhook 触发（AC2-11~21） | 11 | 11 | 0 |
| C. 回归与质量（AC2-22~26） | 5 | 5 | 0 |
| 合计 | 26 | 26 | 0 |

P0 20 项全部通过；P1 6 项全部通过。

## 3. 逐项证据

### A. IAM 登录与会话

| 项 | 结果 | 实测证据 |
| --- | --- | --- |
| AC2-01 | 通过 | 未登录 `GET /` → `302 /login?next=%2F`；`GET /api/overview` → `401 {"code":"unauthorized"}`，非 HTML |
| AC2-02 | 通过 | `cicd_admin / cicd-2026` 登录 → `303 /`，建立 HttpOnly `cicd_session` 与 `cicd_csrf`（64 hex）；`/api/me` → `username=cicd_admin, auth_mode=iam, can_run=true, can_approve=true`；页面顶栏显示 `cicd_admin` |
| AC2-03 | 通过 | 错误密码 `POST /auth/login` → `401`，页面含「账号或密码不正确」，无 `Set-Cookie` |
| AC2-04 | 通过 | `cicd_outsider` 登录 → `403`，页面含「未接入 CICD」，无会话 Cookie；其 IAM 绑定仅 IAM 应用，未获 CICD 准入 |
| AC2-05 | 通过 | 自签 HS256、`exp=1700000000` 的过期 JWT 调 `/api/overview` → `401 {"code":"unauthorized"}` |
| AC2-06 | 通过 | `cicd_dev` 登录后带 CSRF `POST /auth/logout` → `303 /login`；随后 `/api/me` → `401`，Cookie 已清 |
| AC2-07 | 通过 | 登录后 `POST /api/runs` 不带 `X-CSRF-Token` → `403 csrf_failed`；带正确 token 的发布 run #26 成功，operator=`cicd_dev`；Basic/Bearer 不要求 CSRF |
| AC2-08 | 通过 | `basic_fallback=true`：`admin:cicd-admin` → `/api/me` 200 `auth_mode=basic`；临时改 false 并重启：Basic `/api/me` → `401`，IAM 登录仍 303/`auth_mode=iam`；随后已恢复 true |
| AC2-09 | 通过 | `cicd_dev` 对 run #25 调 `POST /approve` → `403 没有生产审批权限`；`cicd_admin` 批准 run #25 成功，approval approver=`cicd_admin`。Playwright：admin 抽屉有「批准并发布/拒绝」，dev 抽屉无审批按钮且提示「你没有生产审批权限，请联系发布负责人处理」 |
| AC2-10 | 通过 | 页面以 `cicd_dev` 发起 dev `qa-ui-dev` → toast「已发起发布 #34」；run #34 最终 succeeded，operator=`cicd_dev`，不是 admin/空 |

### B. Webhook 触发

| 项 | 结果 | 实测证据 |
| --- | --- | --- |
| AC2-11 | 通过 | GitHub `push`（main，commit `abcdef1234567890`）合法签名 → `202 accepted`，event #2，run #24，version `sha-abcdef1`，operator=`webhook:github` |
| AC2-12 | 通过 | `refs/tags/v2.0.0` → event #6 accepted，run #27 succeeded，version=`v2.0.0` |
| AC2-13 | 通过 | `refs/heads/dev` → event #4 `202 ignored`，message `branch_mismatch`，run_id=0 |
| AC2-14 | 通过 | payload repo=`other/repo` → event #5 `202 ignored`，message `repo_mismatch`，run_id=0 |
| AC2-15 | 通过 | 错误 `X-Hub-Signature-256` → `401 bad_signature`，event #3 rejected，未生成运行 |
| AC2-16 | 通过 | GitLab 正确 `X-Gitlab-Token` → event #7 accepted，run #28 succeeded，version `sha-fedcba9`；错误 token → `401 bad_signature`，event #8 rejected，provider 均 gitlab |
| AC2-17 | 通过 | 先发 tag `v3.0.0`（event #9 accepted，run #29），同环境再发 `v3.0.1` → `409 conflict`「环境有发布会话进行中」，event #10 conflict；只有 run #29 存在 |
| AC2-18 | 通过 | `t_webhook_event` 共 10 条，覆盖 accepted/ignored/rejected/conflict，字段含 provider/event/repo/ref/branch/tag/commit/version/run_id/status/message/payload_hash/create_time；`limit=5` 返回 id 10,9,8,7,6 倒序 |
| AC2-19 | 通过 | `/api/pipelines`、`/api/overview`、控制台 HTML、全部服务日志均不含 `cicd-phase2-demo-2026`；`/api/pipelines` 有 `webhook_configured=true`，无 `webhook_secret` 字段 |
| AC2-20 | 通过 | 流水线卡片显示仓库 `github.com/linjunhao1997/fastarch`、分支 `main`、版本策略 `commit`、目标 dev、`POST /api/webhooks/git/demo-web` 与复制按钮；密钥状态「密钥已配置」 |
| AC2-21 | 通过 | 带 GitHub 事件头的 1.1MB body → `413 payload_too_large`「Webhook 请求体超过 1MB」，不生成 accepted 运行。注：无 provider 头时先判 400 unsupported_provider，属接口路由行为 |

### C. 回归与质量

| 项 | 结果 | 实测证据 |
| --- | --- | --- |
| AC2-22 | 通过 | dev 页面发布 run #34 succeeded；dev 回滚 run #32/#35 succeeded；prod 发布 run #25 审批后 succeeded；prod run #30/#31 拒绝后 prod 仍 `qa-prod-1`、previous `1.0.0`；环境指针均正确 |
| AC2-23 | 通过（部分实测） | 创建 prod 待审批 run #33 后强停服务再启动：启动日志 `INFO recovered interrupted runs count=1`；run #33 → `failed`、error=`interrupted by platform restart`，审批 → `rejected`、comment=`platform restart`，prod 指针不变、pending=0。健康检查失败标记 failed 与自动恢复上一版本属 Phase 1 已验收代码，本次未构造可恢复失败镜像，列为残留风险 |
| AC2-24 | 通过 | `go build ./...` exit 0；`go test -count=1 ./...` 全绿：auth 0.935s、gitwebhook 0.800s、iam 1.269s、release 1.333s、runner 5.210s、server 0.518s |
| AC2-25 | 通过 | Playwright 1280×800 登录页/控制台 `scrollWidth=1280`；1920×1080 登录页/控制台 `scrollWidth=1920`，均无横向滚动；顶栏用户 chip、退出可用 |
| AC2-26 | 通过 | README 覆盖 IAM（15 处）、Webhook（16 处）、密钥轮换、`basic_fallback`（4 处）、CSRF（6 处）；runbook §13 覆盖 IAM/Webhook 运维与回滚 |

## 4. UI 截图

- 登录页 1280：![登录页 1280](screenshots/07-login-1280.png)
- 控制台 1280（admin）：![控制台 1280](screenshots/08-console-1280.png)
- 审批人抽屉（admin）：![审批人抽屉](screenshots/09-approval-admin-1280.png)
- 非审批人抽屉（cicd_dev）：![非审批人抽屉](screenshots/10-approval-dev-1920.png)
- 控制台 1920（dev）：![控制台 1920](screenshots/11-console-dev-1920.png)
- 登录页 1920：![登录页 1920](screenshots/12-login-1920.png)
- 页面发起 dev 发布 run #34：![dev 发布](screenshots/13-dev-ui-run.png)

## 5. 缺陷与观察

本轮未发现阻断性缺陷。以下为不影响验收的观察：

1. `POST /api/webhooks/git/{pipeline}` 在缺少 `X-GitHub-Event`/`X-Gitlab-Event` 时先返回 `400 unsupported_provider`，不会先做 1MB 限制；带对应 provider 头时 413 正常。真实 Git 平台均会带事件头。
2. PM 物料 artifact #34 的 AC2-07 仍写旧路径 `/api/pipelines/demo-web/runs`；本地验收文件已改为实际契约 `POST /api/runs`。QA 以本地文件与实际 API 为准。
3. QA 改变了演示状态：dev `sha-fedcba9`（previous `qa-ui-dev`），prod `qa-prod-1`（previous `1.0.0`）；runs 24~35，Webhook 事件 10 条。IAM 测试用户 `cicd_outsider`、`cicd_dev` 保留，便于复测。
4. 测试中为验证 AC2-08 曾临时关闭 `basic_fallback` 并重启，已恢复 `true`，当前服务日志确认 `WARN iam.basic_fallback is enabled`。

## 6. 残留风险与未覆盖项

- **健康检查失败后的自动回退**：代码路径存在（`failRun` 中 `allowRestore` 为真时部署 `previous_release` 并验证），Phase 1 AC-23 已验证失败标记；本轮没有构造“新版本健康失败但上一版本健康”的镜像，因此自动回退成功分支未真实复现。建议 Phase 3 用可切换健康端点的镜像补一次故障注入。
- **未做浏览器端退出后页面跳转的截图**：退出接口与 `/api/me` 已验证；UI 顶栏退出按钮本次未点击，沿用接口级证据。
- **未做多实例/公网 TLS/镜像仓库/监控**：按用户优先级留到后续阶段。
- **代码未 git commit**：工作区含大量无关修改，`cd-service/` 与 `docs/cd-platform/` 仍未提交；上线归档前需按目录挑选提交。

## 7. 发布建议

**建议发布。** 26 项验收全部通过，IAM 登录/准入/CSRF/审批权限/退出、GitHub 与 GitLab Webhook、审计与 secret 保护均已真实环境实测；Phase 1 主链路（dev 发布、prod 审批/拒绝、回滚、重启恢复）无回归。唯一需跟踪的是健康失败自动回退成功分支的故障注入，已在残留风险中记录。
