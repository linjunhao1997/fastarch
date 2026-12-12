# FastArch 管理前端（admin-web）

单一 React + TypeScript + Vite 前端，承载全部五个控制台（IAM、消息中心 sender、任务工作台 flow、企业官网 home、CICD cd）的管理界面。

## 目录结构（垂直切片）

```
src/
├── app/      应用壳：入口(main/App)、路由聚合(router/routes)、布局页(Index/Home)、
│             控制台选择页(ConsoleSelectPage)、跨服务导航(ServiceNav)、全局样式（登录页在 shared/pages）
├── shared/   公用：跨服务复用的基建
│   ├── api/          request（token/错误处理/数据范围头注入）、app-context（CONSOLE_REGISTRY 与当前 console）、menu-dict-api（按 console 拼前缀）
│   ├── components/   通用组件（布局壳、AuthWrapper、删除确认、错误态、Suspense 包装…）
│   ├── context/      ConsoleContext（当前 console 标识与展示名）、DataScopeContext（数据命名空间下拉与切换，ADR-0010）
│   ├── hooks/        通用 hooks（表格查询、错误处理、提交锁、权限/通知 Provider…）
│   ├── pages/        通用页面（登录页、菜单管理、字典管理——按 console 读写对应服务的库）
│   ├── theme/        主题 token
│   ├── types/        公用类型（应用、菜单、字典、权限码、命名空间、文案）
│   └── utils/        工具函数
├── iam/      IAM 服务专属（自包含）：api/components/pages(Account|Application|Authentication|Authorization Management)/types
├── sender/   sender 专属：api、types、pages(RecordListPage/TemplateManagementPage)、router.tsx（path 与菜单种子对齐：/sender/records、/sender/templates）
├── flow/     flow 专属：api、types、pages(TaskWorkbenchPage/QuestionCenterPage/MembersPage)、router.tsx
├── home/     home 专属：api、types、components(HomepageReleaseDrawer…)、pages(HomepageEditorPage/HomepagePreview/PublicHomepagePage)、router.tsx
└── cd/       cd 专属：api、types、components、pages(PipelinesPage/ReleasesPage/ContainersPage/ImagesPage/ClustersPage/WorkloadsPage)、router.tsx
```

**归属判定**：某段代码只服务一个业务域 → 放该域目录；两个及以上域复用 → 放 shared/。
import 统一走 `@/` 别名（指向 src/），从路径即可看出归属。

## 关键机制

- **统一登录 + 控制台选择（ADR-0008）**：全平台只有 `/login` 一个登录页（IAM 为唯一身份权威，无 `/sender/login`）。登录成功跳 `/console-select`，由 `CONSOLE_REGISTRY`（iam `/`、sender `/sender`、flow `/flow`、home `/home`、cd `/cd`）选择进入哪个控制台并写入 `app_console`；控制台由路由子树确定，深链接直达也能正确设置前缀。
- **数据范围切换（ADR-0010）**：`DataScopeContext` 从 `GetMyProfile.namespaces`（准入数据命名空间集合）渲染左上角下拉，选中 code 经请求层以 `X-Fa-Namespace-Code` 头下发；切换时清空 React Query 缓存防串数据。控制台（功能）与数据范围（业务数据归属）正交。超管不显示切换器（ADR-0009）。
- **五棵控制台子树**：`/`、`/sender`、`/flow`、`/home`、`/cd` 是独立受保护子树（`AuthWrapper consoleKind=...`），共用 `IndexPage` 布局；另有公开官网页 `/site`（无需登录，读 home 已发布内容）。
- **菜单/字典按 console 走**：`shared/api/app-context.ts` 读取当前 console，`menuApi`/`dictApi` 据此拼 `/iam`、`/sender` 等前缀，React Query 缓存键带 console 隔离。菜单可见性为**纯码门槛**：服务端返回全量启用菜单、不做角色过滤，前端按菜单 `permission_code` 与持有码过滤（ADR-0002/0004）。
- **权限码**：`shared/types/permissions.ts`，与后端各服务的 `method_permissions.go` 词汇对齐。
- **Vite 代理**：IAM 前缀（`/account` `/application` `/authorization` `/authentication` `/iam`）→ `IAM_BASE`（默认 :8080；本机 IAM 配置为 :18081，需环境变量覆盖）；`/sender` → :8081；`/flow` → :8082；`/home` → :8083；`/cd` → :8085（`CD_GATEWAY` 可覆盖）。与路由 path 重合的前缀用 bypass 放过 `text/html` 导航给 SPA。

## 开发

```bash
pnpm install
pnpm dev      # http://localhost:4173（vite.config.ts 固定 4173：5173 落在 Windows 保留端口段会 EACCES）
pnpm build
pnpm test
```
