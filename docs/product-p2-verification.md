# 产品设计评审 P0–P2 落地与验证

> ⚠️ **历史记录（2026-11-22 验证）**：其中 CICD `http://127.0.0.1:8084` 与 `?sso=1` Cookie 会话交换机制已于 2026-12-05 下线——CICD 控制台并入 admin-web `/cd`（cd gateway 8085），无独立登录/SSO 链路，现行见 `cd-service/README.md`。其余验证结论保持当时状态。

> 范围：登录后工作台、跨服务导航、Flow 待办与目标流水线、CICD 发布前检查、IAM 业务视图、消息中心模板闭环、官网发布保护、统一状态语义与空态/403/角色引导。
>
> 验证日期：2026-11-22。环境：本机 Windows，admin-web `http://127.0.0.1:4173`，CICD `http://127.0.0.1:8084`。

## 1. 用户路径

| 能力 | 入口 | 结果 |
| --- | --- | --- |
| 工作台首页 | 登录后 `/console-select` | 问候语、待处理总数、四张待办卡、最近访问、全部应用 |
| 顶部跨服务导航 | 内部控制台顶栏 | 工作台 / IAM / 消息中心 / Flow / 官网 / CICD 一键切换；窄屏收为下拉 |
| CICD 入口 | 工作台或顶部导航 | 新标签页打开 `http://<host>:8084/?sso=1`，服务端完成 Cookie 会话交换 |
| 回工作台 | CICD 顶栏「← 工作台」 | 本地回到 `http://127.0.0.1:4173/console-select` |
| Flow 待办 | `/flow` 首屏四张统计卡 | 可开工 / 待我回答 / 待我确认 / 被阻塞；支持工作台深链 `?focus=ready|blocked` |
| Flow 目标流水线 | 目标折叠面板 | 完成进度、当前角色、角色阶段条、角色说明弹窗 |
| CICD 发布前检查 | 新建发布表单「下一步：发布前检查」 | 流水线启用、环境占用、版本格式/重复、审批门禁逐项检查；生产发布必须二次勾选 |
| IAM 业务视图 | 用户列表「列设置」 | 默认隐藏 ID、版本、审计字段；开关持久化到 `iam.account.showTechnical` |
| 消息模板闭环 | `/sender/templates` 行内「预览/测试」 | 识别 `{{name}}` 与历史 `{name}` 变量，实时渲染、测试发送；记录进入发送记录并可追踪 |
| 官网发布保护 | 官网编辑器发布按钮 | 线上/草稿版本对比、内容摘要、强制预览勾选、站内离开拦截、关闭提醒、线上版本恢复 |
| 统一状态 | 账号/角色/权限/应用/凭证/消息 | 共用 `StatusTag` 的颜色、图标与中文文案 |
| 空态与 403 | 列表与路由守卫 | 空态给出下一步；403 内嵌结果页，显示缺失权限码与「返回上一页 / 回到工作台」 |

## 2. 自动化与构建

```powershell
cd D:\fastarch\frontend-service\admin-web
npm run lint
npx tsc -b
npm test -- --run
npm run build
```

本次结果：lint 通过（0 error / 0 warning），tsc 通过，vitest 2 个文件 5 个测试通过，Vite 构建通过（仅 antd chunk-size 提示）。

CICD 使用 `node --check` 校验内联脚本、`go build` 构建，并已覆盖运行：

```powershell
D:\fastarch\.tmp\cd-service.exe
# 日志：D:\fastarch\.tmp\logs\cd-p2.out.log / cd-p2.err.log
```

消息中心本地验证需分别启动 gRPC 与 HTTP：

```powershell
D:\fastarch\.tmp\sender-service.exe grpc -c D:\fastarch\sender-service\conf\config.yaml
D:\fastarch\.tmp\sender-service.exe http -c D:\fastarch\sender-service\conf\config.yaml
# 监听 127.0.0.1:9091 / 127.0.0.1:8081
```

## 3. UI 冒烟证据

| 场景 | 证据 |
| --- | --- |
| 工作台、待办卡、最近访问、全部应用 | `docs/product-p2-workbench.png` |
| Flow 待办与目标流水线、角色说明 | `docs/product-p2-flow-inbox.png` |
| IAM 用户列表默认隐藏技术字段、列设置 | `docs/product-p2-account-columns.png` |
| 消息模板变量预览与测试发送 | `docs/product-p2-template-preview.png`、`docs/product-p2-template-send.png` |
| 官网发布前确认 | `docs/product-p2-publish-confirm.png` |
| CICD 发布前检查 | `docs/product-p2-cicd-preflight.png` |
| CICD 生产审批门禁 | `docs/product-p2-cicd-prod-gate.png` |
| 403 权限结果页 | `docs/product-p2-403.png` |

冒烟脚本位于 `D:\fastarch\.tmp\ui-test\`：`product-p2-smoke.js`、`cicd-preflight-smoke.js`、`cicd-prod-smoke.js`、`template-send-smoke.js`、`workspace-cicd-smoke.js`、`workspace-flow-focus.js`、`forbidden-smoke3.js`。

关键断言结果：

- 工作台标题存在，四张待办卡渲染，顶部服务导航存在。
- 工作台「Flow 可开工」点击后落到 `/flow?focus=ready`。
- CICD `?sso=1` 后 `/api/overview` 返回 200，顶栏「← 工作台」可回到 `/console-select`。
- 开发环境检查全部通过、确认按钮可点；生产环境默认禁用，勾选生产确认后变为「提交审批」。
- 模板 `{content}` 被识别为变量，填写后预览实时替换；测试发送成功，发送记录出现 `qa.p2@example.com` 与测试内容。
- 清空权限快照后直访用户列表，显示「没有访问权限 / iam.user.list / 返回上一页 / 回到工作台」。
- 管理员在消息中心侧边栏可以看到「发送记录 / 消息模板」，不再显示「暂无可用菜单」。

## 4. 已知边界

- Flow `scope=all` 后端仍只允许 boss；非 boss 只能看 mine/upstream/created。
- 官网目前是「线上版本恢复」，没有多版本历史列表、定时发布和自动回滚。
- IAM 的列设置只落在用户列表；角色、权限、应用列表仍保留原技术字段。
- CICD 与消息中心是本地手工启动的验证进程，未纳入开机启动或部署脚本。
- admin-web 控制台仍有 React 19 与 antd v5 的兼容提示；`Spin tip` 的提示只在嵌套/全屏模式生效，不影响功能。
- 本轮没有提交 Git；工作区包含此前多个任务的未提交修改，不能直接 `git add .`。
