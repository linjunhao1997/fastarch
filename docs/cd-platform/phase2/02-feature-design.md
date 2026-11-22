# CICD Phase 2 产品方案（Feature Design）

- 版本：v0.1
- 日期：2026-11-22
- 角色：产品经理（pm）
- 上游：`01-requirement-spec.md`（任务 #54）
- 下游：架构技术方案、开发实现

## 1. 产品目标

把 CICD 从“单人发布台”变成“团队交付入口”：

1. 代码 push 后自动进入 dev，减少手工动作；
2. 用户用 IAM 身份登录，发布与审批能审计到人；
3. 生产审批权限可控制，不再共享一个 admin。

Phase 2 只做这两条主线。镜像仓库、多实例、TLS 留到后续。

## 2. 信息架构

### 2.1 登录页 `/login`

- 深色顶栏 + 居中卡片，标题「登录 CICD」，副标题「使用公司 IAM 账号」。
- 字段：账号（username 或 email）、密码。
- 主按钮「登录」；错误在卡片内红字展示，不弹 alert。
- 已登录访问 `/login` 直接跳回 `/`。
- 底部一行小字：「仅限公司内网 / 本机回环访问」。

### 2.2 控制台顶栏

- 右侧从「刷新」扩展为：`WSL2 · wslc`、当前用户 chip（显示 `username`，hover 显示 userId 与角色）、「退出」。
- 退出调用 `POST /auth/logout`，清 Cookie 后回登录页。

### 2.3 流水线卡片

新增只读触发信息：

- 仓库：`github.com/linjunhao1997/fastarch`（未配置显示「未配置」）。
- 分支：`main`；版本策略：`commit` / `tag`。
- 触发地址：`/api/webhooks/git/demo-web`，带「复制」按钮。
- 密钥只显示「已配置 / 未配置」，不显示明文。
- 最近触发记录（最多 5 条）：时间、来源（GitHub/GitLab）、ref、版本、结果、关联运行。

### 2.4 运行详情权限

- 所有已接入 CICD 的用户可查看运行详情与日志。
- 生产待审批时：
  - 有审批权限：显示「批准并发布 / 拒绝」。
  - 无审批权限：显示提示「你没有生产审批权限，请联系发布负责人」，按钮不渲染。
- 发起 dev 发布、回滚：所有已接入用户可用；服务端仍校验。

## 3. 核心交互

### 3.1 登录

1. 未登录访问 `/` → 302 `/login?next=/`。
2. 登录页提交账号密码 → CICD 服务端调用 IAM `/authentication/password-auth`（带 `x-fa-app-code: cicd`）。
3. 成功：设置 HttpOnly 会话 Cookie + CSRF Cookie，跳回 `next`（只允许站内相对路径）。
4. 失败：
   - 账号/密码错误：401，页面提示「账号或密码不正确」。
   - 账号未接入 CICD：403，提示「该账号未接入 CICD，请联系管理员」。
   - IAM 不可达：502，提示「IAM 暂时不可用，请稍后重试或使用本机兜底」。
5. 已登录访问 `/login` → 302 `/`。

### 3.2 Webhook 触发

1. Git 侧配置 Webhook URL：`http://<cicd-host>:8084/api/webhooks/git/demo-web`，Content-Type `application/json`，Secret 与流水线一致。
2. GitHub push 到 `main`：
   - 校验 `X-Hub-Signature-256`；
   - 仓库匹配；
   - 版本 `sha-<前7位>`；
   - 自动发起 dev 发布，operator 显示 `webhook:github`。
3. GitHub tag `v1.2.3`：版本取 `v1.2.3`，其余同上。
4. GitLab push：校验 `X-Gitlab-Token`，payload 解析 `ref/after/project.path_with_namespace`。
5. 结果统一 202：
   - 接受：`{"status":"accepted","run_id":..,"version":"..","event_id":..}`
   - 忽略：`{"status":"ignored","reason":"branch_mismatch|repo_mismatch|event_ignored","event_id":..}`
   - 冲突：409 `{"code":"conflict","error":"环境有发布会话进行中"}`，并记录事件为 conflict。
6. `ping` 事件返回 200 `pong`，记录为 ignored。
7. 签名/Token 错误：401，记录 rejected，不产生运行。
8. 请求体超过 1MB：413。

### 3.3 触发记录

`t_webhook_event` 记录：

- provider（github/gitlab）
- event（push/ping）
- repo、branch、tag、commit_sha
- version、run_id
- status（accepted/ignored/rejected/conflict/error）
- message（原因/错误摘要）
- payload_hash（SHA-256，便于对账，不存原文）
- create_time

页面按时间倒序显示最近 5 条；API `GET /api/webhooks?limit=` 默认 20。

## 4. API 契约

| 方法 | 路径 | 认证 | 说明 |
| --- | --- | --- | --- |
| GET | `/login` | 公开 | 登录页 HTML；已登录跳 `/` |
| POST | `/auth/login` | 公开 | 表单 `identifier,password,next`；成功 302，失败 HTML/JSON |
| POST | `/auth/logout` | Cookie+CSRF | 清 Cookie，302 `/login` |
| GET | `/api/me` | Cookie/Bearer | 当前身份与权限 |
| POST | `/api/webhooks/git/{pipeline}` | HMAC/Token | Git 触发 |
| GET | `/api/webhooks` | Cookie/Bearer | 触发记录 |
| GET | `/api/overview` 等 | Cookie/Bearer/Basic 兜底 | 原有接口不变 |

`/api/me` 响应：

```json
{
  "username": "cicd_admin",
  "user_id": "1795311711994004983",
  "is_admin": false,
  "can_run": true,
  "can_approve": true,
  "auth_mode": "iam"
}
```

错误码补充：`403 forbidden`（无权限/未接入应用）、`401 unauthorized`（未登录/Token 失效）、`413 payload_too_large`。

## 5. 权限矩阵

| 操作 | 已接入普通用户 | 审批人/ IAM 管理员 | Basic 兜底 |
| --- | --- | --- | --- |
| 查看概览/运行/日志 | 允许 | 允许 | 允许 |
| 发起 dev 发布 | 允许 | 允许 | 允许 |
| 发起 prod 发布（进入待审批） | 允许 | 允许 | 允许 |
| 批准/拒绝 prod | 拒绝 403 | 允许 | 允许 |
| 回滚 | 允许 | 允许 | 允许 |
| 查看 Webhook 记录 | 允许 | 允许 | 允许 |

审批人来源：`iam.approver_usernames` 配置，或 JWT `isAdmin=true`。Phase 3 接 IAM 权限码后替换。

## 6. 边界与异常

- IAM token 30 分钟过期：API 401，页面跳登录；登录后回原页面。
- Cookie 会话与 CSRF：Cookie 认证的写请求必须带 `X-CSRF-Token`；Bearer 与 Webhook 不需要。
- Webhook 重放：同一 commit 重复触发会因环境忙 409；环境空闲时会重复发布，Phase 2 接受（后续加去重键）。
- 多 pipeline：路径按 pipeline code 定位；仓库/分支不匹配则忽略。
- 密钥轮换：改库中 `webhook_secret` 后，Git 侧同步更新；旧签名立即失效。
- 兜底：`iam.basic_fallback=true` 仅建议本机使用；启动日志打印警告。

## 7. 交付切片

1. IAM JWT 校验、登录/退出、`/api/me`、权限上下文。
2. 登录页与顶栏用户、审批按钮权限显示。
3. 流水线 Webhook 字段、审计表与迁移。
4. Webhook 校验/解析/触发/审计 API。
5. 触发记录 UI。
6. 单测、集成测试、运行手册更新。

## 8. 非目标

- 不做标准 OIDC 授权码、JWKS、refresh token。
- 不做 Git PR 门禁、多仓库聚合、自动生产发布。
- 不做密钥托管/KMS、Webhook 重放去重。
