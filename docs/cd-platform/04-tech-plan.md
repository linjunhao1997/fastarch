# CICD 技术方案（Tech Plan）

- 版本：v1.0
- 日期：2026-11-22
- 角色：架构师（arch）
- 上游：需求 v0.1（#47）、产品方案 v0.1 与验收标准（#48）
- 决策：新增独立服务 `cd-service`，不侵入现有 IAM/flow/home/sender

## 1. 约束与前提

- 单机交付：Windows 11 + WSL2（Ubuntu 24.04）+ `wslc` 3.0.5，不依赖 Docker Desktop。
- 已验证 `wslc pull/build/run` 可用；镜像站 `docker.1ms.run` 可用，`nginx:alpine`、`alpine:3.20` 已就绪。
- 数据库 MySQL 8，独立库 `cd_dev`，与现有服务同实例不同库。
- Phase 1 不做 K8s、多集群、Git Webhook、IAM SSO；为 Phase 2 预留接口边界。

## 2. 架构总览

```
┌──────────────────────── cd-service (:8084) ────────────────────────┐
│  HTTP API + 内嵌控制台 (Basic Auth)                                 │
│  ├─ PipelineService  流水线/环境查询                                 │
│  ├─ RunService       运行创建、状态机、审批、回滚                     │
│  └─ Runner           命令执行接口（wslc build/run/stop/rm + HTTP 探活）│
│         │                                                            │
│         ├── MySQL cd_dev（pipeline/environment/run/release/approval）│
│         └── os/exec → wslc → WSL 容器（cicd-demo-web-dev/prod）     │
└──────────────────────────────────────────────────────────────────────┘
```

### 2.1 模块划分

| 模块 | 职责 | 关键约束 |
| --- | --- | --- |
| `conf` | 加载 YAML 配置 | 密码只来自配置文件，不打印 |
| `pkg/store` | GORM 模型、迁移、查询 | 迁移启动时串行执行，失败 fail-fast |
| `pkg/runner` | 封装 wslc 与 HTTP 探活 | 通过接口注入，单测用 FakeRunner；命令参数全部来自平台模板，不接受用户 shell |
| `pkg/release` | 运行状态机、审批、回滚 | 同一环境互斥；状态只允许白名单迁移 |
| `server` | REST 路由、Basic Auth、静态页 | `/healthz` 免鉴权，其余统一中间件 |
| `web` | 内嵌单页控制台 | 无外部 CDN 依赖 |

### 2.2 关键设计决策

1. **不新增 gRPC/IDL**：Phase 1 只有一个控制面，HTTP REST 足够；避免为了网关而引入 protoc 生成链路。若 Phase 2 要进 IAM 控制台，再补 IDL 与网关前缀 `/cd/`。
2. **运行器接口化**：`Runner` 定义 `Build / Deploy / Verify / Stop`，生产实现 `WSLCRunner`；测试用 `FakeRunner` 驱动状态机，不依赖真实容器。
3. **流程配置由平台预置**：`t_pipeline` 存构建上下文、容器端口、健康路径；不开放用户自定义脚本，消除命令注入面。
4. **发布与运行分离**：`t_run` 是过程（可失败、可审批），`t_release` 是结果（环境版本指针的历史）。环境表只存 current/previous 指针，查询 O(1)。
5. **单进程串行执行器**：每环境一个互斥锁 + goroutine 执行；重启时把未完成运行标记 `failed(interrupted)`，不引入队列中间件。

## 3. 数据模型

```sql
t_pipeline(id, code UK, name, image, build_context, container_port, health_path, description, enabled, create_time, update_time)
t_environment(id, code UK, name, runtime, url, port, requires_approval, current_release_id, previous_release_id,
              status, create_time, update_time)
t_run(id, pipeline_id, environment_id, kind build|rollback, version, image, status, stage, log LONGTEXT,
      error, operator, started_at, finished_at, create_time, update_time)
t_release(id, pipeline_id, environment_id, run_id, version, image, status deployed|superseded|failed, create_time)
t_approval(id, run_id, status pending|approved|rejected, comment, approver, decided_at, create_time)
```

约束：

- `t_run.status ∈ {pending,running,awaiting_approval,succeeded,failed,rejected}`；`stage ∈ {queued,build,approval,deploy,verify,done}`。
- `t_environment.current_release_id/previous_release_id` 外键语义软关联（不建 FK，避免迁移顺序耦合）。
- 环境状态 `ready|degraded|deploying`，仅用于控制台展示。

迁移策略：`//go:embed migrations/*.sql`，启动时按文件名顺序执行，`schema_migrations(version, applied_at)` 记录；每个 SQL 幂等（`CREATE TABLE IF NOT EXISTS` + `INSERT ... WHERE NOT EXISTS`）。

## 4. API 与状态机

### 4.1 路由

见产品方案 §4。实现细节：

- `POST /api/runs` 请求体 `{pipeline, environment, version}`；返回 `{id, status}`，HTTP 202。
- `GET /api/runs/{id}` 返回运行、流水线、环境、审批、最近 200KB 日志。
- 审批接口仅对 `awaiting_approval` 生效，其他状态返回 409。
- 回滚接口要求环境存在 `previous_release_id` 且当前无进行中运行；返回新 run id。

### 4.2 状态迁移表

| 当前 | 事件 | 下一个 | 副作用 |
| --- | --- | --- | --- |
| pending | 执行器启动 | running/build | 记录 started_at |
| running/build | 构建成功（dev） | running/deploy | 无 |
| running/build | 构建成功（prod） | awaiting_approval/approval | 创建 approval(pending) |
| awaiting_approval | approve | running/deploy | approval=approved，记录审批人 |
| awaiting_approval | reject | rejected/done | approval=rejected |
| running/deploy | 容器启动+探活成功 | succeeded/done | 创建 release，环境指针切换 |
| 任一 | 命令失败/探活失败 | failed/done | error 落库，尝试恢复上一版本 |
| succeeded | 环境回滚 | 原 run 不变 | 新建 rollback run 并执行 |

状态迁移只允许表中路径；其他请求返回 409，避免控制台误操作。

## 5. 运行器设计

```go
type Runner interface {
    Build(ctx, BuildSpec) (logs string, err error)
    Deploy(ctx, DeploySpec) (logs string, err error)
    Verify(ctx, VerifySpec) error
    StopContainer(ctx, name string) error
}
```

`WSLCRunner` 实现：

- Build：`wslc build -t <image> --build-arg APP_VERSION=<version> <abs context>`，超时 300s。
- Deploy：`wslc stop <name>`（忽略失败）→ `wslc remove <name>`（忽略失败）→ `wslc run -d --name <name> -p 127.0.0.1:<port>:<containerPort> -e APP_VERSION=<version> <image>`；启动后 sleep 1s 再探活。
- Verify：最多 15 次、每次间隔 1s，GET `http://127.0.0.1:<port><healthPath>`，2xx 即通过；记录最后一次状态码。
- 日志：命令 stdout+stderr 合并，按阶段前缀 `[build]` / `[deploy]` / `[verify]` 写入 run.log；单阶段上限 200KB，超出截断并注明。
- 安全：`image`、`container name` 由 `pipeline.code + env.code + version` 生成并做白名单校验；`version` 正则校验后拼入参数（`exec.Command` 不经过 shell，天然无注入）。

## 6. 并发、失败与恢复

- `release.Manager` 持有 `map[envCode]*sync.Mutex`；创建运行前 TryLock，失败返回 409。
- 运行 goroutine 持有锁直到终态；进程内只有单实例，Phase 2 多实例时换 DB 行锁。
- 部署失败：若环境有 `previous_release_id`，尝试用上一镜像重新部署；恢复成功环境置 `degraded`，失败置 `failed` 并在 run.error 写明「需人工介入」。
- 平台启动：`UPDATE t_run SET status='failed', error='interrupted by platform restart' WHERE status IN ('pending','running','awaiting_approval')`。

## 7. 安全

- 监听 `127.0.0.1:8084`；Basic Auth 账号密码来自 `conf/config.yaml`（本地文件，权限由 OS 管理）。
- 控制台与 API 同一来源；无 CORS 放开。
- 不提供任意命令执行接口；版本号、流水线 code、环境 code 均白名单校验。
- 日志脱敏：不打印配置对象；错误信息只含命令与退出码。

## 8. 可观测性

- 结构化文本日志：`time level component run_id env stage msg`。
- 运行记录自身即审计：operator、时间、阶段、错误、审批。
- `/healthz` 仅表示进程存活；`/api/overview` 给控制台展示环境状态。

## 9. 测试策略（seams）

最高 seam：`release.Manager` + `Runner` 接口。测试只验证外部可见行为：

1. **状态机单测**（FakeRunner）：dev 成功链路；prod 审批前不部署；拒绝；构建失败；部署失败恢复；回滚不需要 build。
2. **HTTP API 集成测试**（httptest + 内存 sqlite 或测试库）：鉴权、参数校验、409 并发、审批权限状态。
3. **运行器单测**：命令参数生成、日志截断、探活重试（httptest server）。
4. **端到端（人工/脚本）**：真实 wslc build/deploy/verify + 回滚 + 容器访问，作为 qa 的验收证据。

不 mock GORM；数据库用 MySQL 测试库，迁移与生产一致。

## 10. 风险与取舍

| 风险 | 影响 | 对策 |
| --- | --- | --- |
| wslc 首次拉取慢/卡住 | 首次发布超时 | 预拉基础镜像；build 前检查镜像存在；错误信息提示 `wslc pull` |
| 端口被占用 | 部署失败 | 启动前检查端口；失败信息指出占用端口 |
| 单进程重启丢执行 | 运行悬挂 | 启动时标记 interrupted，控制台可见并可重发 |
| 无 IAM 集成 | 不能多人分权 | Phase 2 接 IAM SSO + 权限码；当前 Basic Auth + 回环绑定 |
| 容器残留 | 磁盘占用 | 环境级固定容器名，部署前清理；Phase 2 增加镜像 GC |

## 11. Phase 2 预留

- IDL + gRPC 网关，前缀 `/cd/`，接入 IAM `CheckPermission`。
- Git Webhook 触发（commit sha 作为 version）。
- 多运行时（remote agent）抽象：`Runner` 增加 `Runtime` 维度。
- 审批策略可配置（按环境/流水线）。
