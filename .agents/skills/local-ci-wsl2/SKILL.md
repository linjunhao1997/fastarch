---
name: local-ci-wsl2
description: 当前仓库的构建、测试、发布与验收规则。任何涉及 go build、go test、npm build、服务启动、端口测试、发布记录的任务都必须先读本 skill；CI 必须在 WSL2 内运行，QA 必须打 WSL2 端口，禁止用 Windows 本地构建/测试结果验收。
---

# Local CI in WSL2

## 何时使用

任务涉及以下任一动作时，先执行本 skill：

- 构建 Go 服务或前端；
- 跑单元测试、集成测试、验收测试；
- 启动 flow-service / iam-service / cd-service；
- 写 test_report、deployment_record；
- 判断“能不能发布”。

## 强制步骤

1. 确认在从最新 `main` 建出的 `<type>/<task-id>-<slug>` 分支，且 working tree 干净（`git status --porcelain` 为空）。
2. 记录当前 commit SHA。
3. 在项目根目录执行（WSL2 内跑 CI）：

   ```bash
   wsl.exe -d Ubuntu-24.04 -- bash -lc './scripts/ci-wsl2.sh'
   ```

   如果调用方不在项目根目录：

   ```powershell
   wsl.exe -d Ubuntu-24.04 --cd "<项目根目录>" -- bash -lc './scripts/ci-wsl2.sh'
   ```

4. 读取 `.ci/<run-id>/summary.json`，确认 `status=passed`、`commit` 与当前 HEAD 一致。
5. 在 WSL2 内启动服务，QA 用 `curl` / 测试客户端打 `127.0.0.1:<port>`；不要用 Windows 侧 `localhost` 的结果当证据。
6. 工件正文写：commit SHA、CI run id、WSL2 端口、命令、输出摘要。本地路径只能作为辅助，不能作为唯一证据。
7. QA 出具 `passed` 的 test_report 后，由 **arch** 合并到 `main`；dev、qa、ops 不得直接 merge 或 push `main`。

## 禁止

- 在 Windows PowerShell 里 `go build`、`go test`、`npm run build` 后直接写“测试通过”。
- 部署时现场重新 build，而不是使用 `.ci/<run-id>/bin/` 的产物。
- 把 `.tmp` 里的草稿文件当成最终工件提交给 flow。
