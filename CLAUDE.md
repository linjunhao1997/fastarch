# fastarch

## Agent skills

### Issue tracker

Issues 在 GitHub（linjunhao1997/fastarch）上跟踪，通过 `gh` CLI 操作。See `docs/agents/issue-tracker.md`.

### Triage labels

使用五个标准 triage 标签（needs-triage、needs-info、ready-for-agent、ready-for-human、wontfix）。See `docs/agents/triage-labels.md`.

### Domain docs

单上下文布局：根目录 `GLOSSARY.md` + `docs/adr/`。See `docs/agents/domain.md`.

## Local CI (mandatory)

所有构建、测试、发布验收必须在 WSL2 内执行，禁止用 Windows 本地 `go build/test`、`npm build` 的结果作为验收证据。

- 契约：`AGENTS.md`
- 规范：`docs/ci/local-ci-wsl2.md`
- 入口（在项目根目录执行）：`wsl.exe -d Ubuntu-24.04 -- bash -lc './scripts/ci-wsl2.sh'`
- 合并：QA 出具 passed 的 test_report 后，由 arch 合并到 `main`；dev/qa/ops 不得直接 merge。

## Flow MCP multi-agent

多 agent 通过 flow MCP 串任务链、提问、合并门禁的规则见 `docs/agents/flow-mcp.md`。
