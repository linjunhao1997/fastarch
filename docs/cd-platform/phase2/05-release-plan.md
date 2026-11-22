# CICD Phase 2 发布计划（Release Plan）

- 版本：v1.0
- 日期：2026-11-22
- 角色：运维（ops）
- 任务：#59「CICD Phase 2 部署上线与运行交接」
- 依据：`phase2/04-tech-plan.md`、`phase2/07-test-report.md`（26/26 通过）
- 发布目标：把 IAM 统一登录与 Git Webhook 自动触发上线到 `127.0.0.1:8084`，保留 Phase 1 发布/审批/回滚能力

## 1. 发布范围

| 交付物 | 内容 |
| --- | --- |
| `cd-service` Phase 2 | Go 单二进制，内嵌登录页与控制台，监听 127.0.0.1:8084 |
| 数据库迁移 v3 | `t_pipeline` 增加 Webhook 字段；新增 `t_webhook_event` 审计表 |
| IAM 接入 | CICD app code `cicd`，app id `1795311703273831832`；审批白名单 |
| Webhook | `POST /api/webhooks/git/{pipeline}`，GitHub HMAC / GitLab Token |
| UI | `/login`、顶栏用户/退出、审批按钮权限、Webhook 配置与触发记录 |
| 文档 | Phase 2 需求/产品/验收/技术/测试/运行手册 |

不发布：镜像仓库、多实例分布式锁、公网 TLS、监控告警、标准 OIDC 授权码。

## 2. 前置条件

1. IAM 服务 `http://127.0.0.1:8080` 可访问，CICD 应用已创建并绑定演示用户。
2. MySQL `cd_dev` 可连，迁移前已备份。
3. wslc / WSL2 可用，`docker.1ms.run/library/nginx:alpine` 镜像存在。
4. 8084/8088/8089 端口由本机 cd-service 与演示容器占用，无其他冲突。
5. Phase 1 二进制与数据库备份可用，作为平台自身回滚路径。
6. IAM JWT secret、CICD app secret 通过配置/环境注入，不写入仓库。

## 3. 发布阶段

| 阶段 | 内容 | 完成判据 |
| --- | --- | --- |
| P0 备份 | 备份 `cd_dev`、保留 Phase 1 二进制 | 备份文件非空，`mysqldump` 退出 0 |
| P1 构建 | `go build` 生成 Phase 2 二进制 | 构建 exit 0，二进制可执行 |
| P2 迁移 | 停旧进程，启动新二进制 | 日志出现 `migration applied version=3`，`/healthz` 200 |
| P3 冒烟 | IAM 登录、`/api/me`、Webhook ping | 登录 303、me 200、ping 200 pong |
| P4 验收 | 按 26 条 AC 执行 | P0 全通过，P1 记录结果 |
| P5 交接 | 更新运行手册、部署记录 | 运维可按手册完成登录、轮换、回滚 |

## 4. 上线步骤

1. 备份数据库：
   ```powershell
   & 'C:\Program Files\MySQL\MySQL Server 8.0\bin\mysqldump.exe' -uroot -pmysql12345678 cd_dev > 'D:\fastarch\.tmp\backup\cd_dev-20261122-1000.sql'
   ```
2. 构建 Phase 2：
   ```powershell
   cd D:\fastarch\cd-service
   go build -o D:\fastarch\.tmp\cd-service-phase2.exe .
   ```
3. 停 Phase 1 进程，保留旧二进制副本，替换运行二进制。
4. 从 `D:\fastarch\cd-service` 启动：
   ```powershell
   D:\fastarch\.tmp\cd-service.exe -c conf\config.yaml
   ```
5. 检查启动日志：`migration applied version=3`、`iam.basic_fallback is enabled`（本机兜底）、`listening addr=127.0.0.1:8084`。
6. 冒烟：
   - `GET /healthz` → 200 `ok`
   - `POST /auth/login` with `cicd_admin` → 303，`/api/me` 返回 `auth_mode=iam`
   - GitHub ping Webhook → 200 `pong`
   - `GET /api/pipelines` 不含 `webhook_secret`
7. 按 `phase2/07-test-report.md` 执行 26 条验收。
8. 归档部署记录与本轮截图。

## 5. 回滚方案（平台自身）

- **代码回滚（优先）**：停止 Phase 2 进程，用 `D:\fastarch\.tmp\cd-service-phase1.exe` 覆盖启动；Phase 2 新列均有默认值，Phase 1 忽略，数据库无需回滚，Phase 2 后产生的 run/审计保留但 Phase 1 不展示。
- **数据回滚（谨慎）**：恢复 `cd_dev-20261122-1000.sql` 会丢失 Phase 2 后产生的 run/approval/webhook 审计，仅在数据损坏时使用。
- **配置回滚**：把 `iam.basic_fallback` 恢复为 `true`；关闭 IAM 时需同时恢复 Basic Auth 使用方式。
- **演示环境回滚**：`POST /api/environments/{code}/rollback`，回退一个成功版本；不回滚构建产物。

## 6. 密钥轮换

1. 生成新 secret（32 字节以上随机值）。
2. 更新 `t_pipeline.webhook_secret`（`demo-web`），不写入代码/日志。
3. Git 仓库 Webhook Secret 同步替换；旧 secret 立即失效。
4. 用新 secret 发一次 ping 验证 200，再观察 `/api/webhooks?limit=5` 出现 ignored ping 审计。
5. IAM JWT secret 轮换需 IAM 与 CICD 配置同时更新并重启，属于停机操作。

## 7. 验收门禁

- `go build ./...`、`go test -count=1 ./...` 全绿。
- 26/26 AC 通过（P0 20 条全过）。
- 页面/API/日志无 Webhook secret 明文。
- 仅监听 127.0.0.1；TLS 未启用，禁止公网暴露。
- 部署记录、运行手册、测试报告齐全。

## 8. 监控（Phase 2 最小集）

- `/healthz` 每 30s 探测。
- 控制台出现 `failed` 运行、环境 `failed/degraded` 时人工介入。
- `GET /api/webhooks?limit=20` 出现连续 `rejected` 或 `error` 时检查 secret/网络。
- IAM 8080 不可达时登录失败，保留 Basic 兜底并记录事故。
- 日志关键字：`migration applied`、`recovered interrupted runs`、`webhook audit failed`。

## 9. 退出标准

- IAM 用户可登录，顶栏显示真实用户名，退出后回登录页。
- Git push/tag 可自动触发 dev，非法签名/错仓库/错分支被拒或忽略并留审计。
- 非审批人无法批准 prod；审批记录 approver 为 IAM 真实账号。
- Phase 1 dev 发布、prod 审批/拒绝、回滚、重启恢复不回归。
- 运行手册可让另一位工程师完成一次 Webhook 配置与密钥轮换。
