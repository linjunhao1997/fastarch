# CICD Phase 2 部署上线记录

- 版本：v1.0
- 日期：2026-11-22
- 角色：运维（ops）
- 任务：#59「CICD Phase 2 部署上线与运行交接」
- 发布依据：`phase2/05-release-plan.md`、`phase2/07-test-report.md`（26/26 通过）
- 发布结论：**Phase 2 已上线到 127.0.0.1:8084，IAM 登录与 Git Webhook 可用，Phase 1 主链路无回归。**

## 1. 发布信息

| 项 | 值 |
| --- | --- |
| 平台地址 | `http://127.0.0.1:8084`（仅回环） |
| 当前进程 | `D:\fastarch\.tmp\cd-service.exe`，pid `38352`，启动于 2026-11-22 10:10:57 |
| 首轮 Phase 2 启动 | 2026-11-22 10:02:49，pid `38904`；验收期间经历重启，最终 pid `38352` |
| 二进制 | Phase 2 `12,677,632 bytes`；Phase 1 回滚副本 `12,405,248 bytes` |
| 数据库 | MySQL 8，`cd_dev`，迁移版本 3 |
| IAM | `http://127.0.0.1:8080`，CICD app id `1795311703273831832` |
| 演示应用 | `demo-web`，dev `8088`，prod `8089` |
| 发布窗口 | 2026-11-22 10:00 ~ 10:14（UTC+8） |
| 发布人 | admin（ops 归档，dev/qa 协同执行） |

## 2. 上线前检查

| 检查项 | 结果 |
| --- | --- |
| 验收门禁 | 26/26 通过，P0 20 条全过（见 `phase2/07-test-report.md`） |
| 构建与单测 | `go build ./...` exit 0；`go test -count=1 ./...` 全绿 |
| IAM | 8080 可访问；`cicd_admin` 密码登录成功；CICD 应用与用户绑定已生效 |
| 数据库备份 | `D:\fastarch\.tmp\backup\cd_dev-20261122-1000.sql`（37,819 bytes） |
| 二进制备份 | `D:\fastarch\.tmp\cd-service-phase1.exe`（12,405,248 bytes） |
| 端口 | 8084 / 8088 / 8089 均由本机进程监听，无冲突 |
| 配置 | `iam.enabled=true`、`basic_fallback=true`（仅本机兜底）、审批白名单含 `cicd_admin` |

## 3. 发布执行

1. 备份 `cd_dev` 后构建 Phase 2 二进制 `D:\fastarch\.tmp\cd-service-phase2.exe`。
2. 停止 Phase 1 进程（pid 14304），替换运行二进制，从 `D:\fastarch\cd-service` 以 `-c conf\config.yaml` 启动。
3. 启动日志确认：
   - `INFO migration applied version=3 name=000003_phase2.sql`
   - `WARN iam.basic_fallback is enabled`
   - `INFO cd-service listening addr=127.0.0.1:8084`
4. 冒烟：`/healthz` 200；`cicd_admin` 登录 303；`/api/me` 返回 `auth_mode=iam`、`can_approve=true`；GitHub ping 200 `pong`；`/api/pipelines` 有 `webhook_configured=true` 且无 `webhook_secret`。
5. 按 26 条 AC 验收；验收期间为覆盖重启恢复、Basic 关闭、UI 布局等场景执行了受控重启，最终服务于 10:10:58 恢复并确认健康。

## 4. 上线后验证

| 项 | 结果 |
| --- | --- |
| 平台健康 | `GET /healthz` → 200 `ok` |
| IAM 登录 | `cicd_admin` → 303 `/`；`/api/me` → `username=cicd_admin, auth_mode=iam, can_run=true, can_approve=true` |
| 未登录 | `GET /` → 302 `/login?next=%2F`；`/api/overview` → 401 JSON |
| 未准入 | `cicd_outsider` → 403，无会话 Cookie |
| CSRF | 缺 `X-CSRF-Token` 的 `POST /api/runs` → 403 `csrf_failed`；带 token 通过 |
| 审批权限 | `cicd_dev` 批准 prod → 403；`cicd_admin` 可审批，approver 为真实 IAM 账号 |
| GitHub Webhook | push main → 202 accepted，run #24 `sha-abcdef1`；tag v2.0.0 → run #27；坏签名 → 401 rejected |
| GitLab Webhook | 正确 token → run #28 `sha-fedcba9`；错误 token → 401 rejected |
| 审计 | 10 条 `t_webhook_event`，覆盖 accepted/ignored/rejected/conflict；`limit=5` 倒序 |
| Secret | `/api/pipelines`、`/api/overview`、页面、全部日志均不含 `cicd-phase2-demo-2026` |
| Phase 1 回归 | dev 发布 run #34、dev 回滚 run #32/#35、prod 审批 run #25、prod 拒绝 run #30/#31 指针保持 |
| 重启恢复 | 强停重启后 run #33 `failed`、审批 `rejected`，日志 `recovered interrupted runs count=1` |

当前环境指针：

- dev：current `sha-fedcba9`，previous `qa-ui-dev`
- prod：current `qa-prod-1`，previous `1.0.0`
- pending approvals：0
- 运行记录：runs 24~35；Webhook 审计事件 1~10

## 5. 平台自身回滚预案（未触发）

1. **代码回滚（优先）**：停止当前进程，用 `D:\fastarch\.tmp\cd-service-phase1.exe` 覆盖 `cd-service.exe` 启动。Phase 2 新列均有默认值，Phase 1 代码忽略，无需回滚数据库；Phase 2 后产生的 run/审计会保留但 Phase 1 不展示。
2. **数据回滚（谨慎）**：仅在数据损坏时恢复 `cd_dev-20261122-1000.sql`；会丢失 Phase 2 后产生的 run、审批与 Webhook 审计。
3. **配置回滚**：`iam.basic_fallback` 保持 `true` 作为本机 break-glass；关闭 IAM 时改用 Basic Auth 并同步停止 Webhook 自动触发。
4. **演示环境回滚**：`POST /api/environments/{code}/rollback`，只回退一个成功版本；不重建镜像。

## 6. 密钥轮换与交接

- Webhook secret 存 `t_pipeline.webhook_secret`，不进入代码、API 响应或日志；轮换时同时更新数据库与 Git 仓库 Webhook Secret，旧 secret 立即失效。
- IAM JWT secret 为 IAM 与 CICD 共享 HS256 密钥，轮换需双方同时改配置并重启，属于停机操作。
- 运行手册见 `docs/cd-platform/09-runbook.md` 第 13 节；README 见 `cd-service/README.md`。

## 7. 执行偏差与观察

| 偏差/观察 | 影响 | 处理 |
| --- | --- | --- |
| 验收期间为测试 AC2-08 临时关闭 `basic_fallback` 并重启 | Basic API 短暂 401 | 测试后已恢复 `true` 并重启，当前日志确认 WARN；IAM 全程可用 |
| 1.1MB Webhook 在无 provider 头时先返回 400 `unsupported_provider` | 真实 Git 平台均带事件头，不影响 | 带 `X-GitHub-Event` 复测 413 正常，记录为接口路由行为 |
| 健康检查失败后的自动回退成功分支未真实复现 | 潜在未知 | 代码路径存在，Phase 1 已验证失败标记；列入 Phase 3 故障注入项 |
| Phase 2 代码未 git commit | 版本追溯依赖工作区与二进制 | 归档前需只挑选 `cd-service/`、`docs/cd-platform/` 提交，禁止 `git add .` |

## 8. 交付清单

| 交付物 | 位置/说明 |
| --- | --- |
| 平台服务 | `D:\fastarch\.tmp\cd-service.exe`，pid 38352，127.0.0.1:8084 |
| Phase 2 二进制 | `D:\fastarch\.tmp\cd-service-phase2.exe` |
| Phase 1 回滚二进制 | `D:\fastarch\.tmp\cd-service-phase1.exe` |
| 数据库备份 | `D:\fastarch\.tmp\backup\cd_dev-20261122-1000.sql` |
| 源码 | `D:\fastarch\cd-service` |
| Phase 2 文档 | `docs/cd-platform/phase2/01~08` |
| 运行手册 | `docs/cd-platform/09-runbook.md` 第 13 节 |
| 测试报告 | `docs/cd-platform/phase2/07-test-report.md` |
| UI 截图 | `docs/cd-platform/phase2/screenshots/07~13` |

## 9. 签收

- 发布人：admin（ops）
- 验收依据：26/26 通过，P0 全绿
- 状态：**已上线，可交付团队试用；TLS/公网入口/多实例/监控留 Phase 3。**
