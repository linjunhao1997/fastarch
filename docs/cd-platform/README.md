# docs/cd-platform 目录说明

本目录是 cd-service（CICD 平台）**Phase 1（01~10）与 Phase 2（phase2/01~08）的 flow 工件阶段记录**，2026-11-22 前后归档，此后未再更新。它们反映的是当时的设计与验收状态，**不是现行事实源**。

现行事实源：

- 运维/使用/架构：[cd-service/README.md](../../cd-service/README.md)
- 契约：`idl/proto/cd/`；权限码映射：`cd-service/pkg/control/method_permissions.go`
- 库表与迁移：`cd-service/pkg/migrate/migrations/`（000001~000010）；IAM 侧 cd 应用与权限码：`iam-service/pkg/migration/migrations/000023~000026`

阅读本目录时需注意的主要时代差异（记录内均未逐处标注）：

- 平台地址 `127.0.0.1:8084` + 内嵌控制台 + Basic Auth（`cicd_admin`、`curl -u`）→ 现为 gateway **8085** + admin-web `/cd` 控制台 + IAM 权限码判权（应用 code=`cd`，非 `cicd`）。
- API 前缀 `/api/*` → 现 `/cd/*`（仅 `/api/webhooks/git/` 保留）。
- 运行时 `wslc` → 现 `docker` / `k8s`（kind + Harbor）。
- `t_run.kind` 文档中的 `build` → 实际 `release|rollback`；运行阶段现为 `checkout/build/push/deploy/verify` 五阶段 + `approval/rollback`，含 `t_run_stage.outputs_json` 与 `t_artifact` 产物台账。
- 权限码 `cd.release.run`（多处文档）→ 实际为 `cd.release.create`。
- 09-runbook.md 已整体失效（文内有横幅标注）。
- 本批记录的构建/验收方式（Windows `go build` 到 `.tmp`、`Invoke-RestMethod` 取证、无 commit/ci_run_id）早于 2026-11-22 的 WSL2 CI 契约（`AGENTS.md`、`docs/ci/local-ci-wsl2.md`），**不得作为现行流程范例**；现行交付一律走 WSL2 CI + `.ci/<run-id>/` 产物。
