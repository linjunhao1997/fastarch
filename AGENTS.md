# Agent Execution Contract

本文件是仓库级强制契约。任何 AI agent（Codex、Claude Code、Doubao、其他）在本仓库执行**构建、测试、发布、验收**前，必须先读本文件。

## 1. Git

- 所有改动在 feature 分支完成，禁止直接在 `main` 上开发。
- 开发前必须从**最新的 `main`** 建新分支，不能在别人的 feature 分支上继续开发。
- 分支名格式：`<type>/<task-id>-<slug>`
  - `type`：`feat`、`fix`、`chore`、`docs`、`refactor`、`test`、`ci`
  - `task-id`：flow 任务 id；没有 flow 任务时用 `0`
  - `slug`：小写字母、数字、连字符，2–40 个字符
  - 示例：`feat/74-cicd-rename`、`fix/81-login-401`
- 一个任务一条分支；合并后删除分支。
- 每个完成项必须 commit；工作区必须干净才算完成。
- commit message 使用 `type(scope): summary`，body 写验证证据。

## 2. 工件只走 flow MCP

- 交付只通过 flow-service MCP 的 `content_md` 入库；本地文件只是草稿。
- 草稿只允许放在 `.tmp/<task_id>/`，提交工件后删除。
- artifact 正文必须引用 commit SHA，不得以 Windows 本地路径作为唯一证据。

## 3. 合并门禁：验证通过后由 arch 合并到 main

- QA 的 `test_report` 必须是 passed。
- **只有 arch 角色**可以把 feature 分支合并到 `main`；dev、qa、ops 不得直接 merge 或 push `main`。
- 合并前检查：feature 分支工作区干净、`main` 已同步。
- 合并使用 `git merge --no-ff`，保留分支与验证记录；合并后记下 merge commit SHA。
- 合并完成后，由 arch 在 flow 里更新任务/工件，不能只留本地记录。

## 4. 给任务下发者的最小模板

Leader 下发任务时，把下面这段放进 task brief：

```text
EXECUTION CONTRACT (mandatory):
- Branch: 从最新 main 建 `<type>/<task-id>-<slug>`；完成必须 commit，工作区必须干净。
- Merge: QA passed 后由 arch 合并到 main；dev/qa/ops 不得直接 merge。
- Artifact: 只走 flow MCP content_md；本地文件只是草稿。
```

## 5. 多 Agent + flow MCP 协作

- 每个 agent 用自己的 AK/SK 连接 flow MCP，不共享账号；身份决定可见角色。连接配置与工具序列见 `docs/agents/flow-mcp.md`。
- 每个 agent 先用 `whoami` 查自己当前角色和可担任角色；不预设某个 agent 固定持有哪些角色。A/B 只是示例，一个账号可以持多个角色，多个 agent 也可以分担同一角色。
- 任务链按角色顺序推进（boss → analyst → pm → arch → dev → qa → ops），不按 agent 名称绑定：谁持有该角色、谁有该任务 owner 权限，谁处理。下游用 `create_task(parent_task_id=上游)` 建子任务，先 `accept_task` 上游，再 `start_task` 自己；规划角色 `submit_task`，实施角色 `finish_task`。
- 问题不会自动产生：交接点必须显式 `raise_question`，被问角色用 `my_questions` + `answer_question` 闭环。`answer_kind=evidence` 的 `evidence` 必须是合法 commit SHA / 工单号 / 部署单 / 文档链接，否则 3001001 / 3001023。
- 合并门禁：qa 出具 passed 的 test_report 后，arch 合并 main；ops 部署前必须向 arch 抛 evidence 问题拿 merge SHA，拿到后才 `start_task`。
- BOSS 只 `close_task` 根任务；中间规划任务由下游 `accept_task`，BOSS 不确认。
