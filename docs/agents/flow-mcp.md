# Flow MCP 多 Agent 协作

> 本文说明多个 agent 如何通过 flow-service MCP 串起一条完整任务链。
> 强制契约见根目录 `AGENTS.md`；CI/测试规则见 `docs/ci/local-ci-wsl2.md`。

## 1. 连接方式

flow MCP 的 HTTP 入口：

```text
POST http://127.0.0.1:8082/flow/mcp
```

每个 agent 必须使用**自己的** AK/SK，不共享账号：

```json
{
  "mcpServers": {
    "flow-workbench": {
      "type": "http",
      "url": "http://127.0.0.1:8082/flow/mcp",
      "headers": {
        "x-fa-access-key": "<你的 AK>",
        "x-fa-secret-key": "<你的 SK>"
      }
    }
  }
}
```

- AK/SK 在 IAM 控制台「访问凭证」创建，归属应用选 `flow`，SK 只显示一次。
- 账号需要 `flow.mcp.connect` 权限，否则连 MCP 会 403。
- MCP 转发只带 `X-Fa-App-Code: flow`、不带数据命名空间头：**超管**账号的业务数据操作落默认命名空间；**非超管**账号会因未注入 namespace 被 fail-closed 守卫拒绝（ADR-0010 收口，2026-12-13 起）。凭证携带 namespace 归属待后续 ADR 裁决，现阶段 MCP 请用超管凭证接入。
- 不共享账号：任务 owner、`close_task` 的归属都按账号判定，共用会串。
- 连接后先 `whoami`，看自己当前角色和可担任角色；不要假设自己拥有某个角色。

## 2. 角色与职责

不预设哪个 agent 固定持有哪些角色。每个 agent 连接后先 `whoami`，看当前角色和可担任角色；A/B 只是示例，一个账号可以持多个角色，多个 agent 也可以分担同一角色。

| 角色 | 职责 |
| --- | --- |
| boss | 建根任务、最终验收、close |
| analyst | 需求规格 |
| pm | 产品方案 |
| arch | 技术方案、验收标准、发布计划、合并 main |
| dev | 开发、commit、WSL2 CI、code_change |
| qa | WSL2 端口测试、test_report |
| ops | 部署 `.ci` 产物、deployment_record |

实际能担任哪些角色，以 `whoami` 和 `list_members` 为准；任务归属按 owner 和角色判定，不按 agent 名称。

## 3. 标准任务链

```text
boss 根任务
  └ analyst 子任务 → requirement_spec
      └ pm 子任务 → feature_design
          └ arch 子任务 → tech_plan + acceptance_criteria + release_plan
              └ dev 子任务 → code_change
                  └ qa 子任务 → test_report
                      └ ops 子任务 → deployment_record
boss close 根任务
```

> 链路按角色顺序推进；A/B 只是示例，不代表固定分工。

## 4. 每一步的工具序列

### 4.1 规划角色

1. boss：`create_task`（不传 `parent_task_id`）建根任务。
2. analyst：`create_task(parent_task_id=根)` → `submit_task(artifact_type=requirement_spec)`。
3. pm：`create_task(parent_task_id=analyst)` → `submit_task(artifact_type=feature_design)`。
4. arch：`create_task(parent_task_id=pm)` → `submit_task(tech_plan)`、`submit_task(acceptance_criteria)`、`submit_task(release_plan)`。

规划任务提交后进入 `submitted`，由下游角色 `accept_task` 确认，boss 不确认中间规划任务。

### 4.2 实施角色

1. dev：从最新 `main` 建 `feat/<task-id>-<slug>` 分支 → `create_task(parent_task_id=arch)` → `accept_task(arch)` → 开工前 `raise_question`（如需澄清）→ 被问角色 `answer_question` → `start_task(dev)` → 实现 + commit + WSL2 CI → `finish_task(code_change)`。
2. qa：`create_task(parent_task_id=dev)` → `accept_task(dev)` → `raise_question` 向 dev 要 commit/CI 证据 → dev `answer_question` → `start_task(qa)` → WSL2 端口测试 → `finish_task(test_report)`。
3. ops：`create_task(parent_task_id=qa)` → `accept_task(qa)` → `raise_question` 向 arch 要 merge SHA → arch 合并后 `answer_question` → `start_task(ops)` → 部署 `.ci` 产物 → 冒烟 → `finish_task(deployment_record)`。

### 4.3 收口

boss：确认所有直接子任务已结束 → `close_task(task_id=根, summary_md=验收汇总)`。汇总落为 `acceptance_summary` 工件。

## 5. 问题必须显式抛出

问题不会自动产生。没有调用 `raise_question`，`t_question` 就是 0 条。

- `raise_question(task_id, to_role_code, body, answer_kind, options)`：任务立刻变 `blocked`。
- 被问角色：`my_questions` 看 open 问题 → `answer_question` 选选项或写结论。
- `answer_kind=evidence`：`evidence` 字段必须是合法证据（commit SHA / 工单号 / 部署单 / 文档链接），否则 3001001 / 3001023；CI run id 写在 `text`。
- 父任务有未闭环问题时，下游 `create_task` 返回 3001033；问题闭环后才能建子任务。
- 问题最多经 `escalate_question(question_id, to_role_code, body, options)` 向上升级 3 层；`reopen_question` 仅原提问人或 boss 可用。

## 6. 合并门禁

flow 的任务链没有 `arch → qa` 的反向边，所以架构师合并**不是**一个 arch 子任务，而是 ops 开工前的门禁：

1. qa 完成 `test_report`，结论 passed；
2. arch 在仓库执行 `git merge --no-ff <feature>` 到 `main`，记录 merge SHA；
3. ops 向 arch 抛 `answer_kind=evidence` 的问题，arch 用 merge SHA 回答；
4. ops 拿到回答后才 `start_task` 并部署。

没有 merge SHA，ops 不得开工。

## 7. 常见错误码

| 码 | 含义 |
| --- | --- |
| 3001032 | 任务不归当前账号所有，不能 close/作废 |
| 3001033 | 父任务还有未闭环问题，不能建子任务 |
| 3001034 | 缺上游 Markdown 物料，不能 start_task |
| 3001036 | 未 start_task，不能 finish_task |
| 3001001 / 3001023 | evidence 缺失或形态不合法 |

## 8. 最小验收

- 根任务 + 5 层子任务全部 `done`；
- 至少 2 条 question 从 `open` 到 `answered`；
- `test_report` 含 commit SHA、CI run id、WSL2 端口、命令输出；
- `deployment_record` 含 merge SHA；
- 根任务 close 生成 `acceptance_summary`。
