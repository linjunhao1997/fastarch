# CICD MVP 代码变更说明

- 版本：v0.1.0（首个可运行版本）
- 日期：2026-11-22
- 角色：开发（dev）
- 对应任务：#50「实现 CICD 平台 MVP 与演示流水线」
- 上游依据：`01-requirement-spec.md`、`02-feature-design.md`、`03-acceptance-criteria.md`、`04-tech-plan.md`

## 1. 交付内容

在 `D:\fastarch\cd-service` 新建独立 Go module，实现单机版持续交付平台 CICD：

- 构建：调用 `wslc build` 把应用打成镜像，构建参数 `APP_VERSION=<version>` 注入版本号；
- 部署：`wslc run -d` 启动容器，按环境分配回环端口，容器名、端口由平台统一管理；
- 校验：部署后轮询 `/healthz`，通过才推进版本指针；
- 审批：生产环境在构建完成后进入 `awaiting_approval`，人工批准才会部署；
- 回滚：把上一版本镜像重新部署，不重新构建、不需要审批；
- 恢复：服务重启把遗留的进行中运行标记为失败，并拒绝悬挂审批，避免"永远转圈"；
- 控制台：内嵌单页 HTML，不依赖 Node 构建，二进制即可交付。

本次代码规模约 1970 行（Go/SQL/HTML/YAML），新增文件 20 个。

## 2. 关键实现

### 2.1 数据模型（`pkg/model/model.go`，5 张表）

| 表 | 作用 | 关键字段 |
| --- | --- | --- |
| `t_pipeline` | 流水线定义 | code、image、build_context、container_port、health_path |
| `t_environment` | 环境 | code、port、url、need_approval、status、current/previous_release_id、current/previous_version |
| `t_run` | 一次发布/回滚 | kind、version、image、status、stage、log、error、operator、起止时间 |
| `t_release` | 成功发布的镜像指针 | pipeline_id、environment_id、version、image、run_id |
| `t_approval` | 审批记录 | run_id、status、comment、approver、decided_at |

迁移通过 `embed.FS` 内嵌（`pkg/migrate`），首次启动自动建表；种子写入 `demo-web`、`dev`(8088)、`prod`(8089)。启动时先执行迁移再对外监听，重启不会丢数据。

### 2.2 发布状态机（`pkg/release/manager.go`）

```
pending → running(build) → [prod: awaiting_approval] → deploy → verify → succeeded
                                     ↘ rejected
任一阶段失败 → failed（部署/校验失败时自动尝试上一版本，成功则环境 degraded）
rollback → running(deploy) → verify → succeeded/failed
```

- 每个环境一把进程内互斥锁，叠加数据库活跃运行检查；并发第二次请求返回 409，不会产生第二条记录。
- 审批只允许 `awaiting_approval` 状态的运行；拒绝后环境版本指针不变。
- 回滚读取 `previous_release_id`，新建一条 `kind=rollback` 的运行，不进入构建、不触发审批。
- 失败恢复：部署后校验失败时，若存在上一版本，重新部署并校验；成功把环境标为 `degraded`，并在错误信息追加"已自动恢复上一版本"。
- 重启恢复：`pending/running/awaiting_approval` 统一置 `failed`，error=`interrupted by platform restart`；同时把 pending 审批置 `rejected`，comment=`platform restart`。

### 2.3 运行器（`pkg/runner/runner.go`）

`Runner` 接口含 `Build / Deploy / Verify / StopContainer`，生产实现为 `WSLCRunner`：

- 命令以参数数组传给 `exec.CommandContext`，不经过 shell，版本号先做正则白名单校验；
- 每条命令有超时（默认 300s），输出合并后按阶段写入运行日志；
- 部署前先清理同名旧容器，部署后等待端口可连接；
- 日志单阶段最多保留 200KB，整体 400KB，超出按字节安全截断（不切断 UTF-8 字符）。

### 2.4 HTTP 层（`server/server.go`）

- 仅监听 `127.0.0.1`；除 `/healthz` 外全部要求 HTTP Basic Auth，账号来自配置；
- REST 路由：overview / pipelines / environments / runs / approve / reject / rollback；
- 统一错误结构 `{"code","error"}`；400/401/404/409/500 与业务语义一一对应；
- 请求体限制大小，未知字段拒绝，避免脏输入。

### 2.5 控制台（`web/index.html`）

单文件单页应用，原生 JS + fetch：概览卡片、环境卡片（当前/上一版本、访问地址、回滚二次确认）、运行列表与详情抽屉、新建发布弹窗、待审批批准/拒绝。颜色与状态文案统一，窄屏自动单列。

## 3. 自测结果（开发阶段）

| 验收项 | 结果 | 证据 |
| --- | --- | --- |
| AC-01 健康探针 | 通过 | `GET /healthz` → 200 `ok` |
| AC-02 鉴权 | 通过 | 无凭证 `/api/overview` → 401；`admin:cicd-admin` → 200 |
| AC-03 建表与种子 | 通过 | 首次启动自动建表；重启后 dev/prod 与历史运行仍在 |
| AC-04 重启中断恢复 | 通过 | 造 prod 待审批运行后重启：run #8 `failed`，error=`interrupted by platform restart`，审批 `rejected`，环境回到 `ready` |
| AC-05 dev 主链路 | 通过 | run #1（0.1.0）`succeeded`，阶段 build→deploy→verify |
| AC-06 镜像产出 | 通过 | `wslc images` 可见 `cicd/demo-web:0.1.0`、`1.0.0` 等 |
| AC-07 容器端口 | 通过 | `wslc list`：`cicd-demo-web-dev` `127.0.0.1:8088->80/tcp` |
| AC-08 页面与版本 | 通过 | `http://127.0.0.1:8088/` 200，标题 `CICD Demo`，显示 `1.0.0` |
| AC-09 健康检查 | 通过 | `http://127.0.0.1:8088/healthz` 200 |
| AC-10 阶段日志 | 通过 | 运行详情 log 含 `[build] $ wslc build…`、`[deploy] 启动容器…`、`[verify] GET …` |
| AC-11 版本指针 | 通过 | dev 首次发布后 `current=0.1.0`，`previous` 为空 |
| AC-12 生产待审批 | 通过 | run #2（0.2.0）停在 `awaiting_approval`；此时 8089 仍为旧版本 |
| AC-14 审批通过 | 通过 | 批准后 run #2 `succeeded`，8089 返回 0.2.0，审批记录含 admin/时间/意见 |
| AC-15 审批拒绝 | 通过 | run #6（0.9.0）拒绝后 `rejected`，prod 仍为 0.2.0，审批记录 `rejected` |
| AC-16 dev 免审批 | 通过 | dev 运行未出现 `awaiting_approval` |
| AC-17/18 版本切换与回滚 | 通过 | dev 0.2.0 成功后回滚：run #4 `kind=rollback` `succeeded`，8088 `/version` 回到 0.1.0，指针 current=0.1.0/previous=0.2.0 |
| AC-19/20 回滚语义 | 通过 | 回滚日志只有 deploy/verify，无 build、无审批 |
| AC-21 非法版本 | 通过 | `bad version` → 400「版本号不合法…」，未新增运行记录 |
| AC-22 并发冲突 | 通过 | 同环境连续两次请求，第二次 409「环境有发布会话进行中」，仅 run #5 一条记录 |
| AC-23 健康检查失败 | 通过 | 临时把 health_path 改为 `/missing`：run #7 `failed`，error=`验证 失败：健康检查未通过：GET … 返回 404` |
| AC-24 日志截断 | 通过 | 单元测试覆盖 400KB 截断，UTF-8 安全；运行详情可查看 |
| AC-30 构建与测试 | 通过 | `go build ./...` 退出 0；`go test ./...` 全绿（release 1.2s、runner 5.1s） |
| AC-31 配置外置 | 通过 | 代码无硬编码密码；账号/DSN/镜像源均在 `conf/config.yaml`，密码可用 `CD_PASSWORD` 覆盖 |
| AC-32 文档 | 通过 | `cd-service/README.md` 覆盖启动、发布、审批、回滚、故障处理 |

补充单元测试（`pkg/release/manager_test.go` 7 个用例、`pkg/runner/runner_test.go` 3 个用例）：

- dev 成功、prod 待审批→批准、拒绝、构建失败、回滚不构建、并发 409、非法版本；
- 探活重试成功、探活失败、日志截断。

## 4. 偏差与已知限制

1. 单机单实例：锁在进程内，多副本部署会退化成"数据库检查 + 竞态窗口"，Phase 1 明确不做多集群。
2. 无 Git Webhook / 镜像仓库推送 / IAM SSO，版本由人工输入，镜像留在本机 `wslc`；均为文档标注的 Phase 2 范围。
3. 健康检查为 HTTP GET，默认 15s 超时；不支持 TCP/脚本探针。
4. 密码为 Basic Auth，仅限回环访问；对外暴露需加 TLS 反向代理（Phase 2）。
5. 回滚只回退一个版本（`previous_release_id`），不做任意历史版本选择；历史版本镜像仍在，可手工扩展。

## 5. 运行方式

```powershell
cd D:\fastarch\cd-service
go build -o ..\.tmp\cd-service.exe .
..\.tmp\cd-service.exe -c conf\config.yaml
```

默认监听 `127.0.0.1:8084`，控制台 <http://127.0.0.1:8084/>，账号 `admin / cicd-admin`。
演示站点：dev <http://127.0.0.1:8088/>，prod <http://127.0.0.1:8089/>。
