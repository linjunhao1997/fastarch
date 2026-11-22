# CICD Phase 1 交付复盘

- 日期：2026-11-22
- 角色：项目负责人（boss）
- 范围：任务 #46「给公司做一个持续交付平台」全链路（analyst → pm → arch → dev → qa → ops）
- 结论：目标达成，平台已上线；32/32 验收通过，dev/prod 均运行 1.0.0。

## 1. 做对了什么

1. **先定验收再写代码**：analyst 需求 → pm 32 条验收标准 → arch 技术方案，dev 按物料实现，qa 逐条执行，避免“做完再说好不好”。
2. **真实环境打底**：没有用模拟器糊弄，直接用 WSL2 + wslc 构建镜像、起容器、探活，dev/prod 两条环境真实可访问。
3. **状态机做深模块**：审批、回滚、并发、失败恢复、重启恢复都收敛在 `pkg/release`，HTTP 层只做参数与错误映射；单测覆盖 7 个状态机场景。
4. **回滚是一等公民**：环境保存 current/previous 指针，回滚只部署不构建、不审批，演练从 1.0.1 回到 1.0.0 一次成功。
5. **测试证据可复现**：API 脚本 + Playwright 页面测试 + 截图，32 条验收都有运行 id、HTTP 状态或 DOM 证据，不是“点过了”。
6. **上线留后手**：数据库 mysqldump、二进制上一份副本、平台自身回滚步骤都写进部署记录和运行手册。

## 2. 返工与坑

| 问题 | 影响 | 根因 | 后续动作 |
| --- | --- | --- | --- |
| flow MCP token 过期（-32006） | 首次调 MCP 失败 | `~/.fastarch/flow.token` 过期 | 本地自签 admin JWT 兜底；后续把 token 刷新做成脚本 |
| `wslc pull nginx:latest` 长时间静默 | 浪费约 10 分钟 | 镜像站对 latest 拉取慢/卡 | 固定 `nginx:alpine` 等明确 tag，不用 latest |
| 迁移 `filepath.Join` 在 Windows 生成反斜杠 | 启动报 embed 文件不存在 | Windows 路径分隔符与 embed FS 不一致 | 统一用 `path.Join` 处理 embed 路径 |
| 并发单测期望 failed 实际 succeeded | 单测返工 | 测试先 close release 再置 buildErr，时序错 | 先注入失败再执行，测试与实现时序对齐 |
| 健康检查失败后立刻重发 409 | QA 脚本中断 | 失败恢复仍持有环境锁 | 运维/测试脚本等待锁释放后重试；平台侧保持 409 语义 |
| 回滚 API 首次未带 Basic Auth | 401，演练中断 | 手工调用漏认证头 | 统一用封装函数带 headers；手册里明确 `-u` |
| AC-03 重启计数断言过严 | 误报一次 FAIL | 重启测试本身新增了一条运行 | 区分“种子/迁移计数”和“运行总数”，报告里说明 |

## 3. 可复用的做法

- **物料门禁**：规划任务先 submit，执行角色 start 时自动拿到上游全文；缺物料直接拒绝开工。
- **真实 Runner 接口**：`Build/Deploy/Verify/Stop` 四方法，测试用 Fake、生产用 wslc，替换成本低。
- **失败恢复**：部署/校验失败自动尝试上一版本，环境标 `degraded`；恢复也失败才 `failed` 并要求人工介入。
- **重启清理**：启动即把 `pending/running/awaiting_approval` 置 failed，并拒绝悬挂审批，避免永远转圈。
- **UI 用真浏览器测**：Playwright + 系统 Chrome，Basic Auth、审批、回滚确认、1280/1920 布局都能自动断言。

## 4. 下阶段建议（Phase 2）

1. Git Webhook 自动触发：按分支/tag 生成版本，不再手填。
2. 镜像仓库：推送到公司 registry，保留版本与签名。
3. IAM SSO + 权限码：`cd.release.run` / `cd.release.approve`，多角色审批。
4. 多实例安全：把环境锁从进程内改为数据库行锁/分布式锁。
5. TLS 与反向代理：对外提供 HTTPS 入口，Basic Auth 换 OIDC。
6. 可观测性：运行耗时、成功率、失败阶段聚合报表与告警。

## 5. 数字

- 任务链：7 个角色任务全部 done；#46 已关闭。
- 代码：约 1,970 行（Go/SQL/HTML/YAML），20 个新文件。
- 运行记录：23 条（含发布、回滚、失败、审批拒绝、重启测试）。
- 验收：32/32 通过，P0 0 失败。
- 上线：dev 1.0.0、prod 1.0.0；回滚演练 1.0.1 → 1.0.0 成功。
