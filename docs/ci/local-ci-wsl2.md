# 本地 WSL2 CI 与端口测试规范

> 适用范围：本仓库全部服务与前端；脚本会自动发现 `go.mod` 和带 `build` 脚本的 `package.json`。
> 强制契约见根目录 `AGENTS.md`。

## 1. 为什么是 WSL2

- 本机不在公网，无法接 GitHub/GitLab webhook，CI 不能由 push 事件触发。
- 触发键改为 **commit SHA**：先 commit，再在 WSL2 里手动跑 CI。
- Windows 只做编辑；构建、单测、启动、测试全部在 WSL2 内完成，避免“Windows 构建、Windows 测试”混入验收。

## 2. 环境边界

| 层 | 职责 | 禁止 |
| --- | --- | --- |
| Windows | 编辑、IDE、浏览器、git 操作 | 用 Windows 的 `go build/test`、`npm build` 作为验收 |
| WSL2（Ubuntu-24.04） | 构建、单测、启动服务、QA 测试 | 把 Windows `localhost` 的测试结果当证据 |
| flow-service MCP | 任务、角色、工件入库 | 用本地文件代替 `content_md` 工件 |

> **cd-service 运行形态例外（2026-12-13 裁决）**：因 Git Webhook 需从 WSL/容器网络回调宿主机、构建依赖本机 Docker Engine / kind 集群，cd-service 的**本地调试运行**允许在 Windows 宿主或集群内进行（见 `cd-service/README.md`）。例外仅限运行形态——cd-service 的构建、单测与一切验收证据仍以本规范为准，必须由 WSL2 内 `scripts/ci-wsl2.sh` 产出。

## 3. 标准流程

```text
1. 从最新 main 建 `<type>/<task-id>-<slug>` 分支
2. 开发改动
3. commit（记录 commit SHA）
4. WSL2 跑 CI：scripts/ci-wsl2.sh
5. WSL2 内启动服务，QA 打 127.0.0.1:<port>
6. 把 commit SHA + CI run id + 端口证据写进 test_report
7. 部署只取 .ci/<run-id>/ 的产物
```

分支名必须是 `<type>/<task-id>-<slug>`，示例 `feat/74-cicd-rename`；`scripts/ci-wsl2.sh` 会拒绝 `main` 和不符合格式的分支。

## 4. CI 命令

在项目根目录执行（WSL 会继承当前目录；脚本自己解析仓库根，不依赖目录名）：

```powershell
wsl.exe -d Ubuntu-24.04 -- bash -lc './scripts/ci-wsl2.sh'
```

如果调用方不在项目根目录：

```powershell
wsl.exe -d Ubuntu-24.04 --cd "<项目根目录>" -- bash -lc './scripts/ci-wsl2.sh'
```

脚本会：

- 检查 working tree 是否干净，不干净直接失败；
- 自动发现仓库里的 `go.mod`：每个模块跑 `go test ./...`，`main` 包额外 `go build`；
- 自动发现带 `build` 脚本的 `package.json`：跑 `npm ci`（有 lockfile）或 `npm install`，再 `npm run build`；
- 把二进制、前端产物、日志、`summary.json`、`artifacts.sha256` 写到 `.ci/<run-id>/`。

## 5. QA 测试命令

服务必须在 WSL2 内启动。测试也在 WSL2 内执行：

```bash
wsl.exe -d Ubuntu-24.04 -- bash -lc 'curl -i http://127.0.0.1:8085/healthz'
```

`test_report` 必须写清楚：

- `commit`：40 位或 12 位 SHA；
- `ci_run_id`：`.ci/<run-id>` 的目录名；
- `target`：`http://127.0.0.1:<port>`；
- `command`：实际执行的命令；
- `output`：状态码/关键响应摘要。

Windows 侧 `Invoke-RestMethod http://localhost:8085/...` 只能用于人工排查，不能作为验收证据。

## 6. 当前 WSL2 前置条件

`Ubuntu-24.04` 已存在，但目前 PATH 里没有 Linux 版 `go`、`node`。首次使用前需要安装：

```bash
wsl.exe -d Ubuntu-24.04 -- bash -lc 'sudo apt-get update && sudo apt-get install -y golang-go nodejs npm'
```

> 建议 Go 1.23+、Node 20+；安装后用 `go version`、`node -v`、`npm -v` 确认。

## 7. 无 webhook 的替代触发

- 不配置 Git webhook。
- `scripts/ci-wsl2.sh` 以当前 `HEAD` 的 commit SHA 生成 run id：`<timestamp>-<sha12>`。
- 需要重跑时，换一个 commit 或显式传 `CI_RUN_ID` 环境变量。
- 部署记录里必须写 `commit` 与 `ci_run_id`，否则视为无效发布。

## 8. 合并门禁

- QA 出具 `passed` 的 `test_report` 后，才进入合并阶段。
- 合并到 `main` 只能由 **arch** 角色执行；dev、qa、ops 不得直接 merge 或 push `main`。
- 合并前确认：feature 分支干净、`.ci/<run-id>/summary.json` 的 `commit` 与当前 HEAD 一致、`main` 已同步。
- 使用 `git merge --no-ff` 合并，保留分支；合并后记录 merge commit SHA，并回写 flow 工件。
- 合并后由 ops 部署 `.ci/<run-id>/` 里通过 CI 的产物，不得现场重新 build。
