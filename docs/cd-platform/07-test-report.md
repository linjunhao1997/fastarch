# CICD Phase 1 验收测试报告

- 版本：v1.0
- 日期：2026-11-22
- 角色：测试（qa）
- 任务：#51「CICD Phase 1 验收测试」
- 被测版本：cd-service v0.1.0（code_change artifact #29）
- 测试依据：`03-acceptance-criteria.md`（32 项）
- 结论：**32 / 32 通过，P0 全部通过，建议进入部署上线。**

## 1. 测试环境与方法

| 项 | 值 |
| --- | --- |
| 平台 | http://127.0.0.1:8084（Basic Auth admin） |
| 运行时 | WSL2 Ubuntu-24.04 + wslc 3.0.5.0 |
| 数据库 | MySQL 8，库 `cd_dev` |
| API 测试 | PowerShell `Invoke-RestMethod`，脚本 `D:\fastarch\.tmp\qa-api-part1.ps1`、`part2b.ps1`、`qa-api-restart.ps1` |
| UI 测试 | Playwright 1.65 + 本机 Chrome（headless），脚本 `D:\fastarch\.tmp\ui-test\qa-ui.js`、`qa-ui-rollback.js` |
| 构建/单测 | `go build ./...`、`go test ./...`（cd-service） |

测试采用「先写断言、再执行」的方式：每项验收标准对应一条可失败断言，记录实际 HTTP 状态、运行 id、环境指针、容器/镜像、页面 DOM 与截图；关键链路全部经由产品接口与页面操作，不直接改库造结果。

## 2. 总体结果

| 区间 | 项数 | 通过 | 失败 |
| --- | --- | --- | --- |
| A 平台与数据 | 4 | 4 | 0 |
| B dev 发布主链路 | 7 | 7 | 0 |
| C 生产审批 | 5 | 5 | 0 |
| D 回滚 | 4 | 4 | 0 |
| E 失败与并发 | 4 | 4 | 0 |
| F 控制台 | 5 | 5 | 0 |
| G 交付质量 | 3 | 3 | 0 |

P0 项（AC-01~AC-20、AC-22、AC-25~AC-28、AC-30）：全部通过。

## 3. 逐项证据

### A. 平台与数据

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-01 | 通过 | `GET /healthz` → 200，body `ok` |
| AC-02 | 通过 | 无凭证 `/api/overview` → 401；`admin:cicd-admin` → 200 |
| AC-03 | 通过 | 首次启动自动迁移；重启前 DB 计数 `pipeline=1, environment=2, migrations=2`，重启后 `pipeline=1, environment=2, migrations=2`，run 历史 1~18 保留，新增 qa-restart 后为 19 |
| AC-04 | 通过 | 造 prod `qa-restart` 待审批（run #19）后重启服务：run #19 `failed`，error=`interrupted by platform restart`，审批 `rejected`（comment=`platform restart`），prod 回到 `ready / 0.2.0` |

### B. dev 发布主链路

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-05 | 通过 | run #10（0.1.0）：创建 `pending` → 执行 `running` → 最终 `succeeded`，stage `done` |
| AC-06 | 通过 | `wslc images` 含 `cicd/demo-web 0.1.0`（另有 0.2/0.3/0.4/1.0 等历史版本） |
| AC-07 | 通过 | `wslc list`：`cicd-demo-web-dev`，`127.0.0.1:8088->80/tcp`，状态 Up |
| AC-08 | 通过 | `http://127.0.0.1:8088/` 200，`<title>CICD Demo</title>`，页面显示 `0.1.0`，`/version` 返回 `0.1.0` |
| AC-09 | 通过 | `http://127.0.0.1:8088/healthz` → 200 |
| AC-10 | 通过 | run #10 详情日志长度 1088，含 `[build] $ wslc build…`、`[deploy] 启动容器…`、`[verify] GET …` |
| AC-11 | 通过 | 首轮 run #1 发布 0.1.0 后 `current=0.1.0`、`previous` 为空（开发自测记录）；本轮复验 run #10 因历史版本存在，`previous=1.0.0`，指针行为符合“上一成功版本”语义 |

### C. 生产审批

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-12 | 通过 | prod 先发布 0.1.0 并批准（run #11）；再发 0.2.0（run #12）→ `awaiting_approval`，stage `approval` |
| AC-13 | 通过 | 待审批期间 `http://127.0.0.1:8089/version` 仍为 `0.1.0`（未部署新版本） |
| AC-14 | 通过 | 通过控制台点击「批准并发布」并填写意见，prod 自动继续部署，最终 `current=0.2.0`；审批记录含 approver=admin、decided_at、comment=`UI 审批通过：0.2.0 验证通过` |
| AC-15 | 通过 | prod 0.6.0（run #16）拒绝后 `rejected`，prod `current` 保持 0.2.0；审批记录 `rejected`、意见=`验收测试：拒绝 0.6.0` |
| AC-16 | 通过 | dev run #10 全程未进入 `awaiting_approval`，直接 `succeeded` |

### D. 回滚

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-17 | 通过 | dev 0.3.0（run #13，UI 发起）成功；dev 0.4.0（run #15）成功；`current=0.4.0`、`previous=0.3.0` |
| AC-18 | 通过 | 页面点击回滚并二次确认后，run #18 `kind=rollback` `succeeded`；dev `current=0.3.0`、`previous=0.4.0`；`http://127.0.0.1:8088/version` 返回 `0.3.0` |
| AC-19 | 通过 | run #18 详情 `kind=rollback`、`status=succeeded`，日志含 `[deploy]` 与 `[verify]` |
| AC-20 | 通过 | run #18 日志不含 `[build]`，approval 为空（回滚不构建、不审批） |

### E. 失败与并发

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-21 | 通过 | 版本 `bad version with spaces` 与超 32 位字符串 → HTTP 400；最大 run id 操作前后均为 18，未产生记录 |
| AC-22 | 通过 | prod 先发 `conc-a`（run #17）保持待审批活跃，紧接着发 `conc-b` → HTTP 409「环境有发布会话进行中」；随后拒绝 run #17 清理 |
| AC-23 | 通过 | 临时把 `health_path` 改为 `/missing`，run #14 `failed`，error=`验证 失败：健康检查未通过：GET http://127.0.0.1:8088/missing 返回 404` |
| AC-24 | 通过 | run #14 日志可在详情查看，尾部保留 `[verify] GET …/missing`；`pkg/runner/runner_test.go` 覆盖 400KB 截断（保留尾部、UTF-8 安全） |

### F. 控制台

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-25 | 通过 | 未认证 `GET /` → 401，响应头 `WWW-Authenticate: Basic realm="CICD", charset="UTF-8"`；登录后页面标题 `CICD · 持续交付控制台`，含「新建发布 / 运行记录 / 环境」三区 |
| AC-26 | 通过 | 页面选择 dev、输入 `0.3.0`、点击「发起发布」→ toast `已发起发布 #13（pending）`，运行记录出现在列表 |
| AC-27 | 通过 | 待审批时概览横幅显示「有 1 个生产发布等待审批」；点击进入抽屉，出现「生产发布审批」与「批准并发布 / 拒绝」按钮；页面批准后 prod 切到 0.2.0 |
| AC-28 | 通过 | 环境卡片展示当前/上一版本与访问地址；dev 回滚按钮可用，点击弹出「确认将「开发环境」从 0.4.0 回滚到 0.3.0？」，确认后发起 run #18 |
| AC-29 | 通过 | 1280×800：`scrollWidth=1280, innerWidth=1280`；1920×1080：`scrollWidth=1920, innerWidth=1920`，均无横向滚动；状态色实测：待审批 `rgb(180,83,9)`、成功 `rgb(5,150,105)`、失败 `rgb(220,38,38)` |

### G. 交付质量

| 项 | 结果 | 证据 |
| --- | --- | --- |
| AC-30 | 通过 | `go build ./...` exit 0；`go test ./...` exit 0（release/runner 包 ok） |
| AC-31 | 通过 | Go 源码检索 `cicd-admin` / `mysql12345678` / `12345678` 命中 0；账号、DSN、镜像源均在 `conf/config.yaml`，密码可由 `CD_PASSWORD` 覆盖 |
| AC-32 | 通过 | `cd-service/README.md` 含快速开始、发起发布、审批、回滚、常见故障处理 |

## 4. UI 截图

- 概览（1440×900）：![概览](screenshots/01-overview.png)
- 生产审批抽屉：![审批](screenshots/02-approval.png)
- 页面新建发布：![新建发布](screenshots/03-new-run.png)
- 回滚后详情：![回滚](screenshots/04-rollback.png)
- 1280×800 布局：![1280](screenshots/05-layout-1280.png)
- 1920×1080 布局：![1920](screenshots/06-layout-1920.png)

## 5. 缺陷与观察

本轮未发现阻断性缺陷。测试过程中有两处非产品缺陷的观察，已确认不影响验收：

1. **健康检查失败后环境状态为 `failed`**：这是产品设计的预期行为；由于测试把 `health_path` 改成了 `/missing`，自动恢复上一版本同样无法通过校验，故环境保持 `failed`。恢复配置后重新发布 0.4.0 成功，环境回到 `ready`。
2. **AC-11 的“previous 为空”只在首次发布成立**：本轮复验时 dev 已有历史版本，`previous=1.0.0` 属正常；首轮 run #1 的首次发布记录与指针行为已在开发自测中确认。

## 6. 风险与未覆盖项

- 未做多副本并发（Phase 1 单实例，锁为进程内）；未做公网/TLS 暴露测试；未覆盖 Git Webhook、镜像仓库推送、IAM SSO（均为 Phase 2 范围）。
- 未构造真实 400KB+ 构建日志做端到端截断验证，截断逻辑由 `runner_test.go` 单元测试覆盖。
- 生产审批目前只有单一 Basic Auth 账号，审批人即登录账号；多角色权限需 Phase 2 接 IAM。

## 7. 发布建议

**建议发布**。32 项验收全部通过，P0 无失败项；核心链路（dev 发布、prod 审批/拒绝、回滚、失败校验、并发冲突、重启恢复、控制台）均有可复现证据。上线时按 `05-release-plan.md` 执行，保留 `cd_dev` 备份与本次测试截图。
</