# CICD Phase 1 部署上线记录

- 版本：v1.0
- 日期：2026-11-22
- 角色：运维（ops）
- 任务：#52「CICD Phase 1 部署上线与回滚演练」
- 发布依据：`05-release-plan.md`、`07-test-report.md`（32/32 通过）
- 发布结论：**上线成功，dev/prod 均为 1.0.0，回滚演练通过。**

## 1. 发布信息

| 项 | 值 |
| --- | --- |
| 平台地址 | http://127.0.0.1:8084（仅回环） |
| 平台进程 | `D:\fastarch\.tmp\cd-service.exe`，pid 14304 |
| 数据库 | MySQL 8，库 `cd_dev` |
| 运行时 | WSL2 Ubuntu-24.04 + wslc 3.0.5.0 |
| 演示应用 | `demo-web`，镜像 `cicd/demo-web` |
| dev | http://127.0.0.1:8088，容器 `cicd-demo-web-dev` |
| prod | http://127.0.0.1:8089，容器 `cicd-demo-web-prod` |
| 发布人 | admin（ops） |
| 发布窗口 | 2026-11-22 03:00 ~ 03:01（UTC+8） |

## 2. 上线前检查

| 检查项 | 结果 |
| --- | --- |
| 验收门禁 | 32/32 通过，P0 无失败（见 `07-test-report.md`） |
| 构建与单测 | `go build ./...`、`go test ./...` 通过（AC-30） |
| wslc / WSL2 | `wslc 3.0.5.0`，Ubuntu-24.04 Running |
| 基础镜像 | `docker.1ms.run/library/nginx:alpine` 已存在 |
| 端口 | 8084 / 8088 / 8089 均在本机监听，无冲突 |
| 数据库备份 | `D:\fastarch\.tmp\backup\cd_dev-20261122-030003.sql`（32,918 bytes，mysqldump 退出 0） |
| 二进制备份 | `D:\fastarch\.tmp\cd-service-prev.exe`（12,405,248 bytes，上一可运行版本） |

## 3. 发布执行

### 3.1 dev 发布 1.0.0

- 运行：**#20**
- 阶段：build → deploy → verify
- 结果：`succeeded`，dev `current=1.0.0`、`previous=0.3.0`
- 验证：`http://127.0.0.1:8088/` 标题 `CICD Demo`，`/version` 返回 `1.0.0`

### 3.2 prod 发布 1.0.0（人工审批）

- 运行：**#21**
- 构建后状态：`awaiting_approval`；此时 prod 仍为 `0.2.0`，8089 `/version` 为 `0.2.0`
- 审批记录：`approved` · approver `admin` · 2026-11-22 03:00:25 · 意见「上线审批：32 项验收通过，同意发布 1.0.0」
- 审批后：继续 deploy → verify，最终 `succeeded`
- 验证：prod `current=1.0.0`、`previous=0.2.0`，8089 `/version` 返回 `1.0.0`

### 3.3 dev 回滚演练

- 先发 **1.0.1**（运行 **#22**）：`succeeded`，dev `current=1.0.1`、`previous=1.0.0`，8088 `/version=1.0.1`
- 执行回滚：运行 **#23**，`kind=rollback`，`succeeded`，日志只有 deploy/verify，无 build、无审批
- 回滚后：dev `current=1.0.0`、`previous=1.0.1`，8088 `/version=1.0.0`

## 4. 上线后验证

| 项 | 结果 |
| --- | --- |
| 平台健康 | `GET /healthz` → 200 `ok` |
| dev 页面 | 200，标题 `CICD Demo`，版本 `1.0.0` |
| prod 页面 | 200，标题 `CICD Demo`，版本 `1.0.0` |
| dev 容器 | `cicd-demo-web-dev` Up，`127.0.0.1:8088->80/tcp` |
| prod 容器 | `cicd-demo-web-prod` Up，`127.0.0.1:8089->80/tcp` |
| 镜像 | `cicd/demo-web:1.0.0`、`1.0.1` 均在 `wslc images` |
| 数据 | `pipeline=1, environment=2, run=23, release=16, approval=9` |
| 审批留痕 | run #21 审批可查询，含审批人/时间/意见 |

上线后控制台状态：dev/prod 均为 1.0.0，回滚运行 #23 成功。

![上线后控制台](screenshots/00-final-overview.png)

## 5. 平台自身回滚预案（未触发）

1. **进程回滚**：停止当前 `cd-service.exe`，用 `D:\fastarch\.tmp\cd-service-prev.exe` 覆盖启动；数据库结构兼容，无需回滚数据。
2. **数据回滚**：必要时用备份恢复：
   ```powershell
   & 'C:\Program Files\MySQL\MySQL Server 8.0\bin\mysql.exe' -uroot -p -e "DROP DATABASE cd_dev; CREATE DATABASE cd_dev DEFAULT CHARSET utf8mb4;"
   Get-Content 'D:\fastarch\.tmp\backup\cd_dev-20261122-030003.sql' -Raw | & 'C:\Program Files\MySQL\MySQL Server 8.0\bin\mysql.exe' -uroot -p
   ```
3. **环境回滚**：控制台环境卡片点「回滚」，或 `POST /api/environments/{code}/rollback`；只回退一个版本。

## 6. 执行偏差与处理

| 偏差 | 影响 | 处理 |
| --- | --- | --- |
| 回滚演练首次调用 `POST /api/environments/dev/rollback` 未带 Basic Auth | 返回 401，未产生运行 | 补上认证头重试，run #23 成功；记录为操作失误，接口鉴权行为符合预期 |
| dev 当前版本因测试历史为 0.3.0（非 0.2.0） | 无 | 发布 1.0.0 后指针正常推进；回滚演练按实际当前版本执行 1.0.1→1.0.0 |

## 7. 交付清单

| 交付物 | 位置/说明 |
| --- | --- |
| 平台服务 | `D:\fastarch\.tmp\cd-service.exe`，监听 127.0.0.1:8084 |
| 源码 | `D:\fastarch\cd-service` |
| 运行手册 | `docs/cd-platform/09-runbook.md` |
| 需求/产品/验收/技术/发布 | `docs/cd-platform/01~05` |
| 代码变更说明 | `docs/cd-platform/06-code-change.md` |
| 测试报告 | `docs/cd-platform/07-test-report.md` + `screenshots/` |
| 数据库备份 | `D:\fastarch\.tmp\backup\cd_dev-20261122-030003.sql` |
| 二进制备份 | `D:\fastarch\.tmp\cd-service-prev.exe` |

## 8. 上线后监控（Phase 1）

- 每 30s 探测 `http://127.0.0.1:8084/healthz`；
- 控制台出现 `failed` 运行或环境状态 `failed/degraded` 时人工介入；
- `wslc list` 中 `cicd-demo-web-*` 非 Up 即异常；
- 服务日志：`D:\fastarch\.tmp\logs\qa-restart-20261122-025832.err.log`（当前进程），后续按启动时间新建；
- 数据库备份建议每日一次，保留 7 天。

## 9. 签收

- 发布人：admin（ops）
- 验收依据：32/32 通过，P0 全绿
- 状态：**已上线，可交付使用**
