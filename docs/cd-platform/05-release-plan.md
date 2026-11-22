# CICD Phase 1 发布计划（Release Plan）

- 版本：v1.0
- 日期：2026-11-22
- 角色：架构师（arch）
- 目标：在不影响现有 IAM / flow / home / sender 的前提下，交付可运行的持续交付控制面

## 1. 发布范围

| 交付物 | 内容 |
| --- | --- |
| `cd-service` | Go 服务，监听 127.0.0.1:8084，REST + 控制台 |
| 数据库 | 新库 `cd_dev`，5 张表 + 种子流水线/环境 |
| 示例应用 | `cd-service/examples/demo-web`，nginx 静态页，版本可注入 |
| 演示环境 | dev（8088）、prod（8089），容器名 `cicd-demo-web-<env>` |
| 文档 | 需求/产品/验收/技术/发布计划 + 运行手册 |

不发布：K8s、Git 集成、IAM SSO、多租户。

## 2. 前置条件

1. wslc 可用（`wslc version`），WSL2 Ubuntu-24.04 Running。
2. 基础镜像已存在：`docker.1ms.run/library/nginx:alpine`、`alpine:3.20`。
3. MySQL 8 可连，root 可建库；端口 8084/8088/8089 空闲。
4. 本机 Go 1.23+ 可编译。

## 3. 实施阶段

| 阶段 | 内容 | 完成判据 |
| --- | --- | --- |
| P0 环境 | 建 `cd_dev`、确认 wslc/镜像/端口 | `wslc images` 含 nginx:alpine；3306 可连 |
| P1 骨架 | 配置、迁移、模型、健康检查 | 启动成功，表与种子齐全，`/healthz` 200 |
| P2 引擎 | Runner、状态机、审批、回滚 | FakeRunner 单测全绿；真实 dev 发布成功 |
| P3 控制台 | 单页 UI + 静态资源内嵌 | 浏览器可发起/审批/回滚 |
| P4 验证 | 按 32 条验收逐项执行 | P0 项全通过，失败项有记录 |
| P5 上线 | 启动服务、演示发布、手册 | 访问 8088/8089 正常，回滚成功 |

## 4. 发布步骤（上线单）

1. 备份：确认 `cd_dev` 无旧数据或已备份（首次为空）。
2. 构建：`cd cd-service && go build -o ..\.tmp\cd-service.exe .`
3. 启动：`..\.tmp\cd-service.exe -c conf\config.yaml`，日志写 `.tmp\logs\cd-service.err.log`。
4. 自检：`curl -u admin:cicd-admin http://127.0.0.1:8084/api/overview`。
5. 演示发布：API 发起 dev `1.0.0` → 等待 succeeded → 访问 `http://127.0.0.1:8088`。
6. 生产审批：发起 prod `1.0.0` → 确认停在 `awaiting_approval` → 审批 → 验证 `8089`。
7. 回滚演练：dev 升 `1.0.1` 后回滚到 `1.0.0`，确认页面版本回落。
8. 交付：把以上结果写入 `deployment_record`。

## 5. 回滚方案（平台自身）

- 平台进程异常：停止 `cd-service.exe`，用上一二进制重启；数据不受影响。
- 平台版本回退：保留 `cd-service.exe` 上一份副本（`.tmp/cd-service-prev.exe`）。
- 演示环境异常：调用 `/api/environments/dev/rollback`，或手工 `wslc run` 旧镜像。
- 数据库迁移失败：迁移按版本记录，失败时服务 fail-fast，不启动半套表；修复后重跑。

## 6. 验收门禁

- 代码：`go build ./...`、`go test ./...` 通过。
- 功能：验收标准 P0 项全通过（AC-01~AC-20、AC-22、AC-25~AC-28、AC-30）。
- 安全：仅监听 127.0.0.1；无硬编码密码；日志无密码。
- 可运维：启动/停止/日志/回滚步骤写入运行手册。

## 7. 监控与告警（Phase 1）

- 进程：`/healthz` 每 30s 探测（本机脚本即可）。
- 运行：控制台首页「最近运行」出现 `failed` 即人工关注。
- 容器：`wslc list` 中 `cicd-demo-web-*` 非 Up 即异常。
- 日志：`.tmp/logs/cd-service.err.log` 出现 `ERROR` 关键字即排查。

## 8. 时间安排（压缩为一次交付）

| 时间 | 动作 |
| --- | --- |
| D0 上午 | P0/P1：环境、骨架、迁移 |
| D0 下午 | P2：引擎、真实 dev 发布 |
| D0 晚上 | P3：控制台、prod 审批、回滚 |
| D1 上午 | P4：32 项验收、修复 |
| D1 下午 | P5：上线演示、运行手册、交付 |

## 9. 退出标准

- dev/prod 两个环境均可通过平台发布与回滚。
- 审批留痕可查询，失败运行可诊断。
- 服务重启后历史与版本指针不丢。
- 运行手册可让另一位工程师在 30 分钟内独立完成一次 dev 发布。
