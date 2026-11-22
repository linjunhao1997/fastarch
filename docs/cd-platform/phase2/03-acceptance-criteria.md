# CICD Phase 2 验收标准

- 版本：v0.1
- 日期：2026-11-22
- 角色：产品经理（pm）
- 上游：`02-feature-design.md`（任务 #55）
- 说明：P0 必须全过才能上线；P1 可带风险上线并记录。

## A. IAM 登录与会话

### AC2-01 未登录页面跳转（P0）

访问 `/` 未带 Cookie/Bearer，返回 302，`Location` 为 `/login?next=/`。
访问 `/api/overview` 未认证，返回 401 JSON，不返回 HTML。

### AC2-02 IAM 登录成功（P0）

使用 `cicd_admin / cicd-2026` 在 `/login` 提交，CICD 调 IAM 成功，设置 `cicd_session`（HttpOnly）与 `cicd_csrf`，302 回 `/`；页面顶栏显示 `cicd_admin`。
`GET /api/me` 返回 `auth_mode=iam`、`can_run=true`、`can_approve=true`。

### AC2-03 错误密码（P0）

错误密码登录返回 401，页面显示「账号或密码不正确」，不设置会话 Cookie。

### AC2-04 未接入应用拒绝（P0）

使用一个未准入 CICD 的 IAM 账号登录，返回 403，提示「该账号未接入 CICD」，不设置会话 Cookie。

### AC2-05 Token 过期（P0）

构造一个签名正确但 `exp` 已过的 JWT 调 `/api/overview`，返回 401；页面带过期 Cookie 访问 `/` 跳登录页。

### AC2-06 退出登录（P0）

登录后 `POST /auth/logout`（带 CSRF）返回 302 `/login`，会话 Cookie 被清除；再访问 `/` 跳登录。

### AC2-07 CSRF 防护（P0）

Cookie 登录后，不带 `X-CSRF-Token` 调 `POST /api/runs`（body 指定 demo-web/dev）返回 403；带正确 token 通过。
Bearer 调同一接口不需要 CSRF。

### AC2-08 Basic 兜底（P1）

`iam.basic_fallback=true` 时，`admin:cicd-admin` Basic Auth 可访问 API 与页面，`/api/me` 返回 `auth_mode=basic`；改为 false 后 Basic 返回 401。

### AC2-09 审批权限（P0）

非审批人（`isAdmin=false` 且不在白名单）调 `POST /api/runs/{id}/approve` 返回 403；审批人调用成功，`t_approval.approver` 等于 IAM username。
无审批权限的用户在待审批详情页看不到「批准并发布」按钮。

### AC2-10 真实操作者（P0）

IAM 用户从页面发起 dev 发布，`t_run.operator` 等于该 IAM username，不是 `admin` 或空。

## B. Webhook 触发

### AC2-11 GitHub push 触发（P0）

对 `demo-web` 配置仓库 `github.com/linjunhao1997/fastarch`、分支 `main`、密钥；发送合法 `X-Hub-Signature-256` 的 push（commit `abcdef123456`），返回 202 `accepted`，生成 dev 运行，版本 `sha-abcdef1`，operator `webhook:github`。

### AC2-12 tag 触发（P0）

发送 `ref=refs/tags/v2.0.0` 的合法 push，版本为 `v2.0.0`，生成 dev 运行。

### AC2-13 分支过滤（P0）

发送 `ref=refs/heads/dev` 的合法 push，返回 202 `ignored`，原因 `branch_mismatch`，不生成运行。

### AC2-14 仓库过滤（P0）

payload 仓库为 `other/repo`，合法签名，返回 `ignored`，原因 `repo_mismatch`，不生成运行。

### AC2-15 伪造签名（P0）

错误 `X-Hub-Signature-256` 返回 401，生成 `rejected` 审计记录，不生成运行。

### AC2-16 GitLab Token（P0）

`X-Gitlab-Token` 正确时触发；错误时 401。两者都记录 provider=gitlab。

### AC2-17 并发冲突（P0）

dev 环境有运行中发布时再发合法 Webhook，返回 409，事件状态 `conflict`，只存在一个运行。

### AC2-18 Webhook 审计（P0）

每次调用（accepted/ignored/rejected/conflict）都写入 `t_webhook_event`，字段包含 provider、event、repo、branch/tag、commit、version、run_id、status、message、payload_hash、create_time。
`GET /api/webhooks?limit=5` 按时间倒序返回最近 5 条。

### AC2-19 密钥不泄露（P0）

`GET /api/pipelines`、`GET /api/overview`、登录页、控制台 HTML、服务日志中均不出现 `webhook_secret` 明文；页面只显示「已配置」。

### AC2-20 触发信息展示（P1）

流水线卡片显示仓库、分支、版本策略、Webhook URL 与「复制」按钮；密钥状态显示「已配置」。

### AC2-21 请求体限制（P1）

超过 1MB 的 Webhook body 返回 413；不写 accepted 运行。

## C. 回归与质量

### AC2-22 Phase 1 主链路不回归（P0）

页面发起 dev 发布成功；prod 发布进入 `awaiting_approval`，审批人批准后部署成功；回滚成功；拒绝保持指针。

### AC2-23 健康检查与失败恢复（P0）

健康检查失败仍标 failed 并自动尝试上一版本；重启后遗留运行标 failed、悬挂审批置 rejected。

### AC2-24 构建与单测（P0）

`go build ./...` 与 `go test ./...` 全绿；新增 JWT/Webhook 单测覆盖签名、版本、过滤。

### AC2-25 UI 布局（P1）

1280×800 与 1920×1080 下登录页、控制台无横向滚动；顶栏用户与退出可用。

### AC2-26 文档（P1）

README/运行手册补充 IAM 配置、Webhook 配置步骤、密钥轮换、Basic 兜底关闭方法。

## 统计

- P0：20 条
- P1：6 条
- 合计：26 条
