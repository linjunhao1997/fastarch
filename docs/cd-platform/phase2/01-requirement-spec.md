# CICD Phase 2 需求规格：Git 自动触发与 IAM 统一登录

- 版本：v0.1
- 日期：2026-11-22
- 角色：需求分析师（analyst）
- 父目标：任务 #53
- 状态：待产品/架构评审

## 1. 问题陈述

CICD Phase 1 已经能可靠完成构建、部署、审批与回滚，但离“团队日常使用”还差两步：

1. **发布入口靠人**：版本号要手填、发布要手点，代码合入后不会自动进入 dev；研发容易忘记发，版本号也容易与实际 commit 脱节。
2. **身份靠共享账号**：平台只有一个 Basic Auth 账号，无法知道“谁发起的、谁批的”，也没有办法按人控制生产审批权限；这在公司内部推广时不可接受。

如果不补这两块，CICD 只能作为单人演示工具，无法承担团队交付入口。

## 2. 解决方案

- **Git 自动触发**：为流水线配置仓库、分支、Webhook 密钥与版本策略。Git push / tag 事件通过带签名的 Webhook 调用 CICD，平台校验签名、仓库、分支后，自动按 commit/tag 生成版本并发起 **dev** 发布；生产仍走人工审批。
- **IAM 统一登录**：CICD 不再维护账号密码，用户在登录页通过 IAM 认证，平台校验 IAM 签发的 JWT（签名、过期、应用准入），拿到真实 userId/username；生产审批仅允许配置的审批人或 IAM 管理员执行。写操作的操作者、审批人全部来自 IAM 身份。
- **兼容与兜底**：保留仅本机回环可用的 Basic Auth 兜底开关，默认开启用于本地应急；生产环境应关闭。API 继续支持 `Authorization: Bearer`，方便 CI/脚本调用。
- **触发审计**：每次 Webhook 调用记录 provider、仓库、分支/tag、commit、版本、生成的 run id、结果与失败原因，可在控制台查看。

## 3. 用户故事

1. 作为研发工程师，我希望 push 到 `main` 后自动触发 dev 发布，这样不用手工点发布。
2. 作为研发工程师，我希望打 `v1.2.3` tag 时自动用 tag 作为版本，这样版本号与发布标签一致。
3. 作为研发工程师，我希望普通 commit 触发时版本自动带短 SHA，这样能反查到代码。
4. 作为研发工程师，我希望非目标分支的 push 被忽略，不要误发 dev。
5. 作为研发工程师，我希望错误仓库的 Webhook 被拒绝，避免把别的项目发到本流水线。
6. 作为运维，我希望 Webhook 必须带合法签名/Token，伪造请求无法触发发布。
7. 作为运维，我希望同一环境已有发布时 Webhook 返回冲突而不是排队堆积，避免并发覆盖。
8. 作为运维，我希望每次 Webhook 触发都有审计记录，能回答“这次发布是谁/什么事件触发的”。
9. 作为团队成员，我希望用公司 IAM 账号登录 CICD，不再记第二套密码。
10. 作为团队成员，我希望登录后页面显示我的真实姓名/账号，而不是统一的 admin。
11. 作为发布负责人，我希望只有被授权的审批人才能批准生产发布，普通成员只能发起 dev。
12. 作为发布负责人，我希望审批记录里的 approver 是 IAM 真实账号，能审计到人。
13. 作为安全负责人，我希望未接入 CICD 应用的 IAM 用户被拒绝，不能靠猜 URL 进入。
14. 作为安全负责人，我希望 token 过期后自动回登录页，API 返回 401。
15. 作为安全负责人，我希望 Cookie 登录的写操作有 CSRF 防护，Bearer/Webhook 不受影响。
16. 作为运维，我希望 IAM 故障时可用本机 Basic Auth 兜底，但该能力可配置关闭。
17. 作为 CI/脚本，我希望继续用 Bearer token 调 API，不依赖浏览器 Cookie。
18. 作为审计人员，我希望 Webhook 密钥不出现在页面、API 响应或日志中。

## 4. 实现决策

- 身份：IAM 密码登录接口签发 HS256 JWT；CICD 用共享密钥校验签名、`exp/nbf`、`admittedAppIds` 是否包含 CICD 应用 ID；取 `userId/username/isAdmin`。
- 权限：所有已接入 CICD 的用户可查看与发起 dev 发布；生产审批要求 `isAdmin=true` 或用户名在 `approver_usernames` 配置中；后续 IAM 暴露权限码后替换为 `cd.release.approve`。
- 会话：登录成功后 CICD 设置 HttpOnly `cicd_session` Cookie（SameSite=Lax）；另设非 HttpOnly `cicd_csrf`；Cookie 认证的 POST/PUT/PATCH/DELETE 必须带 `X-CSRF-Token` 且与 Cookie 一致。
- 兜底：`iam.basic_fallback=true` 时保留旧 Basic Auth，仅建议回环使用；身份标记为 `basic:admin`，拥有全部权限。
- Webhook：路径 `POST /api/webhooks/git/{pipeline_code}`；GitHub 用 `X-Hub-Signature-256` HMAC-SHA256；GitLab 用 `X-Gitlab-Token` 常量时间比较；两者都支持 `ping`。
- 版本策略：`tag` 取 `refs/tags/<tag>`；`commit` 取 `sha-<前7位>`；版本统一过现有白名单正则。
- 目标环境：Webhook 只自动发 dev；`webhook_environment` 字段可配，但生产环境仍受审批约束。
- 数据：`t_pipeline` 增加 repo_url、branch_filter、webhook_secret、version_strategy、webhook_environment；新增 `t_webhook_event` 审计表。
- API：新增 `/auth/login`、`/auth/logout`、`/api/me`、`/api/webhooks/git/{code}`、`/api/webhooks`；现有 API 契约不变。
- UI：新增登录页；顶栏显示当前用户与退出；Webhook 触发记录在控制台可见；无审批权限时隐藏审批按钮。

## 5. 测试决策

- 外部行为测试：用真实 HTTP 请求验证登录、401/403、CSRF、Webhook 签名、分支过滤、版本生成、冲突、审计记录。
- IAM 集成测试：用本地 IAM 的 `cicd_admin` 账号登录，验证 token 准入与 operator/approver 真名；用未接入 CICD 的用户验证 403。
- Webhook 测试：构造 GitHub/GitLab 原始 body 与 HMAC，覆盖合法、坏签名、错仓库、错分支、tag、commit、环境忙。
- UI 测试：Playwright 验证登录跳转、登录成功、当前用户、退出、无审批权限隐藏按钮。
- 回归：Phase 1 的 32 条验收重跑核心链路（dev 发布、prod 审批、回滚、并发、重启恢复）。

## 6. 不在本期范围

- 标准 OIDC/OAuth2 授权码流程、JWKS 非对称密钥、refresh token。
- GitLab/GitHub PR 检查、合并门禁、多仓库聚合。
- 镜像仓库推送、签名、保留策略。
- 多实例分布式锁、K8s/多集群、TLS 公网入口。
- 细粒度权限码（等 IAM 把权限快照暴露给业务侧后再做）。

## 7. 成功标准

1. 配置好 Webhook 后，push 目标分支能自动产生 dev 运行；tag 发布版本等于 tag。
2. 伪造签名、错分支、错仓库、环境忙都不会错误地产生发布。
3. 未登录访问控制台跳转登录页；IAM 登录成功后可看到真实用户名。
4. 未接入 CICD 的 IAM 用户登录返回 403；非审批人批准 prod 返回 403。
5. token 过期后 API 返回 401、页面回登录页；Cookie 写操作缺 CSRF 返回 403。
6. Webhook 密钥不出现在任何 API 响应、页面与日志。
7. 原有 Phase 1 主链路不回归，32 条验收中的 P0 仍通过。
