---
status: accepted
supersedes: ADR-0008
---

# 数据命名空间：application 回归功能语义，数据隔离由 namespace 承担

> 2026-12-04 用户裁决。ADR-0008 把 application 同时当成功能边界与数据边界，导致一张 `t_r_user_application` 被多处消费、快照与实时两种时效混用、GLOSSARY/proto 注释停留在旧模型。本裁决引入独立的**数据命名空间**维度，让 application 回归纯功能/控制台语义。

## 背景与问题

ADR-0008 的方向（身份/数据范围/权限码/控制台四正交）是对的，但数据范围的载体仍是 application，而 application 在本项目已被定义为「接入平台的业务系统」，并承担三项功能语义：

1. 菜单/字典按 `application_id` 隔离；
2. 权限码归属 `application_id`，且码的第一段等于应用 code（服务段命名空间）；
3. 控制台路由子树与菜单前缀编译期固定（iam/sender/flow/home）。

用同一实体再做数据隔离会带来三个结构性障碍：权限词汇表按租户翻倍、菜单种子按租户复制、控制台无法动态化。同时 `t_r_user_application` 被快照路径（JWT claim → 数据范围校验）与实时路径（账号归属过滤、凭证创建校验、下拉摘要）以两种时效消费，产生「新增绑定须重登、移除绑定 claim 仍放行」的不一致。

## 决策（2026-12-04 用户确认）

- **数据命名空间（Data Namespace）**：新增实体 `t_namespace`（`id`、`code`、`type`、`name`、`status` + 审计列）。`code` 全局唯一——请求头只传 code、不传 type，必须能唯一定位。`type` 取 `organization` / `project` / `customer`，**纯分类标签**：只要用户绑定该 namespace，即可访问其数据，三种 type 的隔离规则完全一致。后续新增 type 只加枚举值，不改鉴权链路。
- **术语消歧**：`application.code` 既有称谓「服务段命名空间」（权限码前缀，如 `iam.order.*` 的 `iam` 段）保留；新实体在 GLOSSARY 与文档中所有位置定名为「**数据命名空间**」，禁止简称「命名空间」造成混淆。
- **用户绑定**：新增 `t_r_user_namespace`（`user_id` + `namespace_id`，唯一键防重），表达数据准入，支持**多对多**。`t_r_user_application` 保留但语义收窄为「可进入哪些业务系统控制台」，不再参与数据隔离。
- **JWT claim**：新增 `admittedNamespaceIds []int64`，登录时从 `t_r_user_namespace` 快照；原 `admittedAppIds` 保留，语义收窄为控制台准入。**快照语义不变**：令牌有效期内 namespace 绑定变更不生效（与 ADR-0008 同一取舍，本期不改为实时查库）。
- **数据范围选择**：请求头改为 `x-fa-namespace-code`，网关 `WithMetadata` 透传为 gRPC metadata。IAM 入站拦截器把 code 解析为启用 namespace id，校验 ∈ `admittedNamespaceIds` 后才注入 `dataNamespaceId`；失败 fail-closed（拒绝，不降级）。`x-fa-app-code` 不再承担数据范围职责。
- **数据归属键**：sender / home / flow 的业务数据表（消息模板、发送记录、首页配置、首页发布历史、任务、工件、成员等）新增 `namespace_id`，隔离查询统一按它过滤。这些表中原有的 `application_id` 是**常量**（sender=2、flow=3、home=4），仅表示「本库属于哪个业务系统」，保留但不再参与数据隔离；须在迁移注释中写明二者分工，防止重演一表多义。
- **功能配置不动**：菜单、字典、权限码、角色、控制台仍按 `application_id` 隔离。admin 按当前应用上下文管理功能配置；非 admin 的功能可见范围仍由 application 决定，与数据命名空间无关。
- **数据范围双轨（澄清 2026-12-05）**：本 ADR 只把**业务数据**的隔离维度换成 namespace，`t_namespace` 不承担全部数据边界。数据范围实际分两层，互不替代：
  - **业务域**：sender / home / flow 的业务表按 `dataNamespaceId`（来自 `x-fa-namespace-code`）隔离；
  - **IAM 管理域**：账号、角色、权限码、访问凭证仍按 `dataAppId`（来自 `x-fa-app-code`）隔离，`operatorDataScope` 继续读它，属于 ADR-0008 的未变更条款。
  两者正交：准入应用（`t_r_user_application`）是**功能入口集合**，决定能进入哪些控制台；准入命名空间（`t_r_user_namespace`）是**业务数据集合**，决定能看哪些业务数据。不得因为本 ADR 就把 IAM 管理域也迁到 namespace——那是独立的架构改动，需另立 ADR。
- **主表位置**：`t_namespace` 与 `t_r_user_namespace` 落在 **IAM 库**，是唯一事实来源。IAM 负责定义、绑定与 claim 签发；业务服务只存 `namespace_id`，凭 claim 校验，**不跨库查 namespace 定义**。
- **admin 语义**：平台超管（`is_super_admin`）跨全部 namespace 旁路数据隔离，与现状一致。租户/项目级管理员（仅管本 namespace）本期不引入，留待后续 ADR 定义。

## Considered Options

- **A · 系统级隔离（承认 ADR-0008 现状）**：零运行时改动，只清理术语与残留代码。否决——无法表达「同一 sender 内 A 客户与 B 客户各有模板与记录」。
- **B · 独立 tenant 实体**：application 回归功能语义，新增 `t_tenant` + `tenant_id`。方向正确，但 `tenant` 是架构术语，与产品界面的「组织/客户」语言不一致，且与既有「服务段命名空间」术语无区分度。
- **C · 数据命名空间 + type（选定）**：一张表 + 一个 type 字段统一表达组织/项目/客户，一套绑定、一个请求头、一个 claim。新增隔离维度只加 type 值，鉴权链路不动。代价是 type 纯标签无法表达差异化规则——本裁决确认三种 type 规则一致，若将来出现差异需拆分策略。

## Consequences

- **改造面**：IDL 契约（请求头/claim/profile 返回）、IAM 迁移与拦截器、三个业务服务的迁移与查询 WHERE 条件、前端 DataScopeProvider 下拉与持久化键。权限码、菜单、字典、控制台四个维度不受影响。
- **术语债必须同步清理**：GLOSSARY 中旧「所属应用 = 数据边界」「准入即数据可见」定义、`authentication.proto` 中「登录锁定应用」注释、`jwt.go` 中 home 残留注释，均须随本 ADR 一并修订，否则新旧语义叠加。
- **快照时效限制仍在**：新增 namespace 绑定须重新登录才能在下拉中看到；移除绑定在令牌到期前仍可访问。若将来要求实时吊销，需放弃无状态 JWT，本期不做。
- **存量数据回填**：业务表新增 `namespace_id` 须给默认值（如「默认」namespace），并将现有数据整体归入，避免迁移后全部不可见。
- **ADR-0008 其余裁决继续有效**：统一登录、令牌不含应用上下文、账号/角色/权限/凭证隔离经 `operatorDataScope`、fail-closed 等条款不变。隔离维度只替换**业务数据**（application_id → namespace_id）；IAM 管理域仍按 `dataAppId` 隔离，详见上文「数据范围双轨」澄清。
