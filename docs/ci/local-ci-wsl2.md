# 本地 WSL2 CI 与端口测试规范

> 适用范围：fastarch 仓库全部服务（flow-service、iam-service、cd-service、frontend-service/admin-web）。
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

## 3. 标准流程

```text
1. 开 feature 分支
2. 开发改动
3. commit（记录 commit SHA）
4. WSL2 跑 CI：scripts/ci-wsl2.sh
5. WSL2 内启动服务，QA 打 127.0.0.1:<port>
6. 把 commit SHA + CI run id + 端口证据写进 test_report
7. 部署只取 .ci/<run-id>/ 的产物
```

## 4. CI 命令

在 Windows 终端执行（只是把命令送进 WSL2，不在 Windows 构建）：

```powershell
wsl.exe -d Ubuntu-24.04 -- bash -lc 'cd /mnt/d/fastarch && ./scripts/ci-wsl2.sh'
```

脚本会：

- 检查 working tree 是否干净，不干净直接失败；
- 对 `flow-service`、`iam-service`、`cd-service` 分别 `go test ./...` 和 `go build`；
- 对 `frontend-service/admin-web` 执行 `npm ci` + `npm run build`；
- 把二进制、前端 dist、日志、`summary.json`、`artifacts.sha256` 写到 `.ci/<run-id>/`。

## 5. QA 测试命令

服务必须在 WSL2 内启动。测试也在 WSL2 内执行：

```bash
wsl.exe -d Ubuntu-24.04 -- bash -lc 'curl -i http://127.0.0.1:8084/healthz'
```

`test_report` 必须写清楚：

- `commit`：40 位或 12 位 SHA；
- `ci_run_id`：`.ci/<run-id>` 的目录名；
- `target`：`http://127.0.0.1:<port>`；
- `command`：实际执行的命令；
- `output`：状态码/关键响应摘要。

Windows 侧 `Invoke-RestMethod http://localhost:8084/...` 只能用于人工排查，不能作为验收证据。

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
