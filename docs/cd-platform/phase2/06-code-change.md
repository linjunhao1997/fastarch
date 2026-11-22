# CICD Phase 2 代码变更说明

- 版本：v0.1
- 日期：2026-11-22
- 角色：开发（dev）
- 任务：#57
- 上游：`04-tech-plan.md`（#56）

## 1. 变更概览

Phase 2 在 Phase 1 的发布状态机上新增两条主线：

1. **IAM 统一登录**：`/login` 登录页、IAM password-auth 代理、JWT 校验、Cookie/CSRF 会话、`/api/me`、按 `isAdmin`/白名单的生产审批权限。
2. **Git Webhook 自动触发**：`POST /api/webhooks/git/{pipeline}`，GitHub HMAC-SHA256 / GitLab Token 验签，仓库/分支/tag/commit 解析，自动发起 dev 发布，写 `t_webhook_event` 审计。

Phase 1 的发布、审批、回滚、并发锁、失败恢复逻辑未改；旧 API 契约保持，Basic Auth 降级为可配置兜底。

## 2. 文件清单

### 新增

| 文件 | 作用 |
| --- | --- |
| `pkg/auth/auth.go` | JWT 校验、身份/权限快照、Cookie/CSRF 会话；深模块接口 `VerifyToken/IdentityFromRequest/Issue/Clear/CSRFOK` |
| `pkg/auth/auth_test.go` | 合法/管理员/无准入/过期/错签名/缺 exp、Bearer/Cookie、CSRF 测试 |
| `pkg/iam/client.go` | IAM `/authentication/password-auth` HTTP 客户端，错误分类 |
| `pkg/iam/client_test.go` | 成功/401/500/空 token |
| `pkg/gitwebhook/webhook.go` | GitHub/GitLab 验签、payload 解析、版本生成、仓库/分支匹配 |
| `pkg/gitwebhook/webhook_test.go` | push/tag/ping、错签名、GitLab Token、过滤、版本白名单 |
| `pkg/migrate/migrations/000003_phase2.sql` | 流水线 5 个 Webhook 字段 + `t_webhook_event` 表 + demo 配置 |
| `pkg/release/phase2_test.go` | `PipelineByCode`、Webhook 审计读写 |
| `server/webhook.go` | Webhook 路由、审计、202/409/401/413 响应 |
| `server/server_test.go` | 登录跳转/401/CSRF/审批权限/Webhook/基本兜底/审计列表集成测试 |
| `web/login.html` | IAM 登录页（响应式、错误内联、密码显隐） |

### 修改

| 文件 | 变更 |
| --- | --- |
| `conf/config.go` | 新增 `iam` 配置段、默认 Cookie 名、启用时必填校验 |
| `conf/config.yaml` | 接入本地 IAM、CICD 应用 id、审批白名单、兜底开关 |
| `pkg/model/model.go` | Pipeline 增 repo/branch/secret/strategy/env 字段；新增 `WebhookEvent`；secret `json:"-"` |
| `pkg/release/manager.go` | `Pipelines` 计算 `webhook_configured`；新增 `PipelineByCode`、`WebhookEvents`、`RecordWebhookEvent` |
| `server/server.go` | 路由重构、认证中间件、登录/退出/`/api/me`、权限校验、安全响应头、CSRF |
| `web/embed.go` | 内嵌 `login.html` |
| `web/index.html` | 当前用户/退出、CSRF 请求头、Webhook 配置与最近触发记录、审批按钮权限 |
| `README.md` | Phase 2 启动、IAM、Webhook、密钥轮换、安全说明 |

## 3. 关键实现

### 3.1 认证

- IAM 登录只在服务端转发，不落库密码。
- JWT 用 HS256 共享密钥校验，强制 `exp`，30 秒 leeway；拒绝非 HS256。
- 准入：`isAdmin` 放行，否则 `admittedAppIds` 必须含 `iam.app_id`。
- 权限：所有准入用户 `can_run=true`；`can_approve = isAdmin || username ∈ approver_usernames`。
- 会话：HttpOnly `cicd_session` + 非 HttpOnly `cicd_csrf`，30 分钟；Cookie 模式写请求校验双提交 CSRF。
- API 支持 `Authorization: Bearer`；Basic 兜底仅在 `basic_fallback=true` 生效。

### 3.2 Webhook

- GitHub `X-Hub-Signature-256` HMAC-SHA256，常量时间比较；GitLab `X-Gitlab-Token` 常量时间比较。
- `secret` 为空 → 404 `webhook_not_configured`，不触发。
- 仓库规范化后比较（兼容 https/ssh/.git）；分支支持逗号分隔与 `*`；tag 不受分支过滤。
- 版本：tag 用 tag 名，push 用 `sha-<前7位>`，统一过 `^[A-Za-z0-9._-]{1,32}$`。
- 只自动发 `webhook_environment`（默认 dev）；生产审批逻辑不变。
- 请求体 1MB 上限；审计存 SHA-256 payload hash，不存原文与 secret。
- 返回：accepted 202、ignored 202、conflict 409、bad signature 401、too large 413。

## 4. 数据库

- 迁移版本 3：`t_pipeline` 增加 `repo_url/branch_filter/webhook_secret/version_strategy/webhook_environment`。
- 新表 `t_webhook_event`，索引 `(pipeline_id, create_time)` 与 `status`。
- `demo-web` 预置仓库 `github.com/linjunhao1997/fastarch`、分支 `main`、目标 `dev`、本地演示 secret。

## 5. 验证结果

- `go build ./...` 通过。
- `go test ./...` 全部通过：auth / gitwebhook / iam / release / server。
- 真实 IAM 登录 `cicd_admin`，`/api/me` 返回 `auth_mode=iam`、`can_approve=true`。
- 真实 GitHub ping 验签返回 `pong`，`/api/pipelines` 不返回 secret，仅 `webhook_configured=true`。
- 迁移 3 启动时成功应用。

## 6. 已知限制

- JWT 共享密钥当前写在配置，生产应换 KMS/非对称。
- 无登录失败限流；本地回环可接受，公网前需加。
- Webhook 重放未做去重；同 commit 重复触发会被环境锁拦成 409，空闲时会重复发布。
- 无标准 OIDC 授权码/JWKS/refresh token；IAM 当前不提供授权码页。
- 页面仅回环可访问；TLS 留到后续。

## 7. 回滚方式

保留 Phase 1 二进制 `D:\fastarch\.tmp\cd-service-phase1.exe` 与迁移前备份
`D:\fastarch\.tmp\backup\cd_dev-20261122-1000.sql`；回滚时停服务、换回二进制、恢复备份。
