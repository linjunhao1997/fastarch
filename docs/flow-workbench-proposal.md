# flow-service：任务工作台与问题闭环（可行性方案）

> 状态：**已被 `docs/flow-workbench-implementation.md` 取代（2026-12 标注）**，本文仅保留作历史设计取舍记录，勿按本文实施。｜ 2026-11-21 ｜ 关联 ADR-0003（契约按服务拆）、ADR-0005（入站判权薄客户端）、宪法 V（派生而非复制）、宪法 XIV（非 CRUD 动作 POST）
>
> 实施与提案的主要偏离（以 implementation 与代码为准）：
> - **MCP 身份**：采用 HTTP `POST /flow/mcp` + 个人 AK/SK（`x-fa-access-key`/`x-fa-secret-key`，需 `flow.mcp.connect` 码），不是 stdio 换 token；`flow-service login` 子命令**从未实现**。
> - **工具清单**：不是 7 个；`escalate_question` 为独立工具（未并入 `raise_question`）；`check_ready` 不传 task_id 时列当前角色 ready 任务（不返回"被卡原因/可替代任务"）。现行工具数以 `tools/list` 为准。
> - **问题状态机**：`t_question.status` 增加了 `discarded`（作废级联，v1.5），不再是"只有 open/answered"。
> - **前端页面**：`QuestionCenterPage.tsx`（非 QuestionBoardPage.tsx）。
> - **数据边界**：ADR-0010 后 flow 业务数据按数据命名空间（`namespace_id`，请求头 `x-fa-namespace-code`）隔离；`application_id=3` 仅为系统标记，不承担隔离。
> - **ADR 编号**：「固化为 ADR-0010」未发生——0010 已被数据命名空间 ADR 占用；关联的 ADR-0007/0008 均已被 ADR-0008/0010 取代。
> - **speckit**：specs/ 工作流已弃用删除，本项目不再走 spec/plan/tasks 流程。

## 0. 一句话结论

**能做，而且不需要引入任何工作流引擎。** 约 90% 的工作是"照 sender-service 复制一个新宿主 + 5 张表 + 两页前端"，10% 是一个必须单独决策的技术点：**MCP 怎么证明"我是谁"**。

你描述的流程（老板提需求 → 需求分析 → 产品经理出方案 → 架构师确认 → 项目经理汇总派发 → 开发 → 测试 → 运维），在这个方案里**不进代码，进数据**：一个环节就是 `t_work_role` 的一行，阻塞就是 `t_question` 的一行，闭环就是那一行 `status` 从 `open` 变成 `answered`。改流程不用改代码，改种子数据。

## 1. 需求 → 落点（可行性速判）

| 你要的功能 | 仓库现有可复用 | 缺口 | 结论 |
|---|---|---|---|
| 一个人担任多个角色 | IAM 账号体系、JWT 身份 | **工作角色表**（与 IAM 授权角色是两回事，见 §2） | 可做 |
| 任务按当前角色隔离 | `authz.Interceptor` + 网关 | `t_task` 新表 | 可做 |
| 阻塞问题可提出、可追踪 | 无 | `t_question` 新表 | 可做 |
| AI 预填选项、人工只做选择 | 无 | `options` JSON 列 + 控制台按钮 | 可做 |
| 问题闭环后任务自动解冻 | 无 | **状态派生，不写代码逻辑**（§3） | 可做，且最省事 |
| 员工问 AI"我的问题闭环了吗" | MCP | `check_ready` 一个查询 | 可做 |
| 控制台看任务/问题/留痕 | admin-web 三层切片、路由即菜单 | 一个 `flow` 域 + 两页 | 可做 |
| 留痕（谁在什么时候改了什么） | 审计字段惯例 | `t_event` 追加表 | 可做 |
| **MCP 确认"当前是哪个人"** | JWT 身份链路 | MCP 是 stdio 进程，没有 HTTP 会话 | **需决策**（§6，方案 A/B） |
| 问题提给别的角色时通知他 | sender-service 消息中心 | 跨服务 gRPC 调用 | 二期，可复用现成能力 |

**唯一真正的技术风险是最后两行，其余都是工作量。**

## 2. 必须钉死的边界：IAM 角色 ≠ 工作角色

这是整个方案最容易做错的地方。

| | IAM 的 Role（`t_role`） | 本方案的工作角色（`t_work_role`） |
|---|---|---|
| 语义 | **授权集合**，挂权限码 | **环节职责**，如"开发""架构师" |
| 作用域 | 归属某个应用（`application_id`） | 归属 flow 应用，但只描述"他管哪一段" |
| 权限来源 | 它就是权限本身 | 不产生任何权限；权限仍由 IAM 判 |
| 存储 | IAM 库 | **flow 自己的库** |

如果把"开发""架构师"建成 IAM 角色，会立刻污染授权词汇：一个人同时是开发和测试时，两套权限码会互相串；而且 IAM 角色是"能做什么操作"，不是"负责哪个环节"，语义根本不同。

**两者只通过 `account_id` 发生关系**：`t_member.account_id` 弱引用 IAM 账号，`t_r_member_role` 记录他能担任哪些工作角色。谁是谁，由 IAM 的 JWT 决定；他能干哪段活，由 flow 的表决定。

## 3. 数据模型（5 张表 + 1 张关系表）

命名与审计字段完全对齐 `sender-service/pkg/migration/migrations/000001_init.up.sql` 的 `t_message_record`：`id bigint` 自增、`version`、`is_deleted`、`created_by/updated_by`、`create_time/update_time(datetime(3))`、`utf8mb4_0900_ai_ci`。

```sql
-- 1) 环节角色：流程的唯一载体。加一个环节 = 加一行。
CREATE TABLE IF NOT EXISTS `t_work_role` (
  `id`             bigint NOT NULL AUTO_INCREMENT,
  `application_id` bigint DEFAULT NULL COMMENT '归属应用，固定 flow 应用 id=3',
  `code`           varchar(64)  NOT NULL COMMENT 'dev/qa/arch/pm/pjm/ops',
  `name`           varchar(64)  NOT NULL COMMENT '开发/测试/架构师/产品经理',
  `stage`          varchar(64)  DEFAULT NULL COMMENT '环节名：编码实现',
  `sort`           int          DEFAULT '0',
  `status`         varchar(16)  DEFAULT 'enabled',
  `version`        bigint       DEFAULT NULL,
  `created_by`     varchar(64)  DEFAULT NULL,
  `updated_by`     varchar(64)  DEFAULT NULL,
  `create_time`    datetime(3)  DEFAULT NULL,
  `update_time`    datetime(3)  DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_work_role_code` (`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 2) 员工档案：account_id 弱引用 IAM，姓名做只读快照（避免每屏跨服务查账号目录）
CREATE TABLE IF NOT EXISTS `t_member` (
  `id`              bigint NOT NULL AUTO_INCREMENT,
  `account_id`      bigint NOT NULL COMMENT 'IAM 账号 id',
  `name`            varchar(64) DEFAULT NULL COMMENT '姓名快照',
  `title`           varchar(64) DEFAULT NULL,
  `current_role_id` bigint DEFAULT NULL COMMENT '当前使用的角色，一人多角色时在这里切',
  ...审计字段同上...
  UNIQUE KEY `uk_member_account` (`account_id`)
) ENGINE=InnoDB ...;

-- 3) 一人多角色（t_r_<左>_<右> 命名）
CREATE TABLE IF NOT EXISTS `t_r_member_role` (
  `member_id`   bigint NOT NULL,
  `role_id`     bigint NOT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`member_id`, `role_id`)
) ENGINE=InnoDB ...;

-- 4) 任务：只存 open / done / discarded 三个终态，绝不存 blocked
CREATE TABLE IF NOT EXISTS `t_task` (
  `id`             bigint NOT NULL AUTO_INCREMENT,
  `application_id` bigint DEFAULT NULL,
  `role_id`        bigint NOT NULL COMMENT '归属环节角色',
  `title`          varchar(255) NOT NULL,
  `brief`          text COMMENT '上下游上下文，替代一期的输出件表',
  `status`         varchar(16) DEFAULT 'open' COMMENT 'open/done/discarded',
  ...审计字段...
  KEY `idx_task_role_status` (`role_id`, `status`)
) ENGINE=InnoDB ...;

-- 5) 阻塞问题：系统的引擎
CREATE TABLE IF NOT EXISTS `t_question` (
  `id`                 bigint NOT NULL AUTO_INCREMENT,
  `application_id`     bigint DEFAULT NULL,
  `task_id`            bigint NOT NULL COMMENT '卡住哪个任务',
  `from_role_id`       bigint DEFAULT NULL COMMENT '谁提的（角色）',
  `to_role_id`         bigint NOT NULL COMMENT '该谁答（角色）',
  `asked_by`           bigint DEFAULT NULL COMMENT '提出人 account_id',
  `body`               varchar(1024) NOT NULL,
  `options`            json COMMENT 'AI 预填选项 [{"id","label","rec"}]',
  `answer`             text,
  `picked`             varchar(32) DEFAULT NULL COMMENT '选中的选项 id',
  `answer_kind`        varchar(16) DEFAULT 'decision' COMMENT 'decision 决策类 / evidence 执行类',
  `evidence`           varchar(255) DEFAULT NULL COMMENT 'evidence 类必填：commit / 工单号 / 部署单 / 文档链接',
  `reopen_count`       int DEFAULT '0' COMMENT '被推翻重开次数，越高说明答案越不可靠',
  `self_answer`        tinyint(1) DEFAULT '0' COMMENT '自问自答标记，不计入正常指标',
  `status`             varchar(16) DEFAULT 'open' COMMENT 'open/answered',
  `parent_question_id` bigint DEFAULT NULL COMMENT '升级链：答不了往上挂',
  `answered_by`        bigint DEFAULT NULL,
  `answered_at`        datetime(3) DEFAULT NULL,
  ...审计字段...
  KEY `idx_q_task_status` (`task_id`, `status`),
  KEY `idx_q_to_role_status` (`to_role_id`, `status`)
) ENGINE=InnoDB ...;

-- 6) 留痕：只增不改，无 version / is_deleted
CREATE TABLE IF NOT EXISTS `t_event` (
  `id`             bigint NOT NULL AUTO_INCREMENT,
  `application_id` bigint DEFAULT NULL,
  `actor_account_id` bigint DEFAULT NULL,
  `action`         varchar(64) NOT NULL COMMENT '提出问题/闭环问题/升级链回填/完成任务',
  `entity`         varchar(16) DEFAULT NULL COMMENT 'task/question/member',
  `entity_id`      bigint DEFAULT NULL,
  `detail`         varchar(1024) DEFAULT NULL,
  `create_time`    datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_event_entity` (`entity`, `entity_id`)
) ENGINE=InnoDB ...;
```

关系：

```mermaid
erDiagram
    t_member        ||--o{ t_r_member_role : "可担任"
    t_work_role     ||--o{ t_r_member_role : "被担任"
    t_work_role     ||--o{ t_task          : "归属环节"
    t_task          ||--o{ t_question      : "被阻塞"
    t_work_role     ||--o{ t_question      : "应答方"
    t_question      ||--o{ t_question      : "升级链"
```

三条硬约束：

1. **`t_task.status` 只有 `open/done/discarded`，永远没有 `blocked`**。被卡是派生出来的，不是存出来的。
2. **`t_question.status` 只有 `open/answered`**，不设"处理中"。中间态越多，可查询性越差，AI 越容易误判。
3. **`options` 用 JSON，`answer` 用文本**。选项是 AI 生成的结构，会变；答案要给人看、给审计看，必须是可读文本。

## 4. 状态怎么"自动"变

一句话：**没人去改任务状态，任务状态是查出来的。**

```sql
SELECT t.id, t.title, t.brief,
       CASE
         WHEN t.status = 'done'      THEN 'done'
         WHEN t.status = 'discarded' THEN 'discarded'
         WHEN EXISTS (SELECT 1 FROM t_question q
                      WHERE q.task_id = t.id AND q.status = 'open') THEN 'blocked'
         ELSE 'ready'
       END AS state
FROM t_task t
WHERE t.role_id = ? AND t.is_deleted = 0;
```

于是"问题闭环 → 任务解冻"不需要任何同步代码：`UPDATE t_question SET status='answered'` 之后，下一次查询自动变 `ready`。也不会出现"问题答了但任务还阻塞"的脏数据——因为根本不存在两份状态。这正是宪法 V 说的**派生而非复制**。

升级链同理：被问的人自己也答不了，就挂一条子问题，父问题保持 `open`；子问题闭环时沿 `parent_question_id` 向上逐级回填答案，最早那条阻塞自然解除。

并发只在"回答"这一个动作上：用 `UPDATE ... WHERE id=? AND status='open'`，`RowsAffected=0` 说明别人已经答过了，直接返回"该问题已闭环"，不加锁。

### 4.1 闭环的证据门槛

不是所有问题都靠一句话能关。按问题性质分两档，档位在提问题时就定死：

| `answer_kind` | 适用 | 闭环条件 |
|---|---|---|
| `decision`（默认） | 口径/决策类：导出要不要含归档、供应商对账拆不拆到 v2.4 | 选一个 `option_id` 或补 `text` 即可；**答案本身就是产出** |
| `evidence` | 执行类：接口报错谁去修、数据不一致怎么补、灰度脚本放量完没完 | 必须带 `evidence`（commit sha / 工单号 / 部署单 / 文档链接），缺失直接拒绝 |

为什么要分：`decision` 的答案是**可被审计的判断**，`evidence` 的答案是**"我确实做了"的声明**。后者不给证据，闭环就是空头承诺——问题变绿了，事没动。

校验放在 service 层，不能只靠前端拦；失败返回业务码 **3001001「闭环证据缺失」**。证据字段落库后，任何一次追溯都能直接点回去看。

### 4.2 归责口径：三类问题别混成一句"这人有问题"

留痕能证明"谁在系统里做了什么"，不能证明"现实里谁做了什么"。所以要分三类看，处置方式完全不同：

| 现象 | 判定依据 | 说明的是 |
|---|---|---|
| 一直不答 | `status='open'` 且 `create_time` 超过该角色阈值 | 不作为（催） |
| 答了不推进 | `answered_at` 之后任务仍 `open` 超过 N 天 | 执行断链（查断点） |
| 答错了 | `reopen_count > 0` | 判断/信息不足（补上下文） |

一张报表就能出来：

```sql
SELECT m.name,
       COUNT(*)                                                   AS answered,
       SUM(q.reopen_count)                                        AS reopened,
       AVG(TIMESTAMPDIFF(MINUTE, q.create_time, q.answered_at))   AS avg_minutes,
       SUM(CASE WHEN t.status = 'open'
                 AND q.answered_at < NOW() - INTERVAL 7 DAY
                THEN 1 ELSE 0 END)                                AS stalled_after_answer
FROM t_question q
JOIN t_member m ON m.account_id = q.answered_by
LEFT JOIN t_task t ON t.id = q.task_id
WHERE q.status = 'answered' AND q.self_answer = 0
GROUP BY m.name;
```

**两条反作弊硬规则：**

1. `answered_by != asked_by`。一人多角色会让同一个人既卡自己、又解自己：指标全绿，事情没动。真要自答，写 `self_answer = 1`，单独统计，不进正常指标。
2. 证据类问题闭环后 N 天内任务仍无进展 → 落一条 `t_event` 告警（`action='闭环未推进'`），用于回查，而不是直接给人扣分。

**一句必须写进文档的话**：这套系统的归责能力上限，取决于"动作是否必须经过系统"。关键动作还在微信和口头里发生，系统只能证明谁最后按了按钮。想让留痕有牙齿，得让"不经过系统就不算发生"。

## 5. 契约与权限码

新增第三个宿主：`flow`（应用 id **3**，服务段 `flow`，gRPC `:9092`，网关 `:8082`，库 `flow_dev`，错误码段 **3001xxx**）。契约放在 `idl/proto/flow/`，包名 `flow.v1`，`go_package` 写全路径，生成物禁止手改。

| Service | RPC | HTTP | 权限码 |
|---|---|---|---|
| MemberService | `GetMe` | `GET /flow/me` | `flow.member.get` |
| MemberService | `SwitchRole` | `POST /flow/me/role` | `flow.member.switch` |
| MemberService | `ListMyRoles` | `GET /flow/me/roles` | `flow.member.get` |
| TaskService | `ListMyTasks` | `GET /flow/tasks` | `flow.task.list` |
| TaskService | `GetTask` | `GET /flow/tasks/{id}` | `flow.task.get` |
| TaskService | `CreateTask` | `POST /flow/tasks` | `flow.task.create` |
| TaskService | `CloseTask` | `POST /flow/tasks/{id}/close` | `flow.task.close` |
| TaskService | `DiscardTask` | `POST /flow/tasks/{id}/discard` | `flow.task.discard` |
| QuestionService | `ListMyQuestions` | `GET /flow/questions` | `flow.question.list` |
| QuestionService | `RaiseQuestion` | `POST /flow/questions` | `flow.question.raise` |
| QuestionService | `EscalateQuestion` | `POST /flow/questions/{id}/escalate` | `flow.question.escalate` |
| QuestionService | `AnswerQuestion` | `POST /flow/questions/{id}/answer` | `flow.question.answer` |
| LogService | `ListEvents` | `GET /flow/events` | `flow.event.list` |

- `ListMyTasks` / `ListMyQuestions` 是 **self-scoped**：不按传参过滤，按 JWT 里的 `account_id` 折算当前角色查。前端传不了别人。
- `AnswerQuestion` 请求体带 `option_id` / `text` / `evidence` 三个可选字段，校验规则在 service 层：`answer_kind='evidence'` 且 `evidence` 为空 → 业务码 **3001001**；`option_id` 必须存在于该问题的 `options` 里；`answered_by` 取自 JWT，不接受入参（宪法 XII 审计字段服务端注入）。
- `RaiseQuestion` 请求体带 `answer_kind`（默认 `decision`），由提问方决定这条问题将来能不能"一句话关掉"。
- `CloseTask` / `DiscardTask` / `EscalateQuestion` / `AnswerQuestion` 都是动作，按宪法 XIV 用 `POST /资源/{id}/动作`。
- 权限码种子写在 `iam-service/pkg/migration/migrations/000017_flow.up.sql`（`000016` 已被占用），照 `000010_sender.up.sql` 的幂等写法：先注册 `t_application(id=3, code='flow')`，再逐条 `INSERT ... WHERE NOT EXISTS`。admin 是超管旁路，不需要额外绑角色。

## 6. MCP：让 agent 知道"我是谁"

这是全案唯一需要你先拍板的地方。

**先说不能怎么做**：绝不能把 `whoami(employee_name)` 做成一个传参工具——那等于没有身份，谁都能冒充任何人，留痕也就失去意义。

现状：`contrib/pkg/authz` 的入站拦截器只从 metadata 的 `Authorization: Bearer <JWT>`（或 cookie）取身份，**只认 JWT，不验签、判权一律委托 IAM**。AK/SK 那条链路目前只用于出站服务账号，入站没有。

### 方案 A（建议先做，零基础设施工改动）

`flow-service` 增加两个子命令：

```
flow-service login      # 调 IAM POST /authentication/password-auth，拿 JWT 存到 ~/.fastarch/flow.token（0600）
flow-service mcp        # stdio 启动 MCP，每次调用带 Authorization: Bearer + X-Fa-App-Code: flow
```

- 身份完全真实：JWT 由 IAM 签发，`accountId` 就是这个人。
- 代价：token 过期要重新 `login`（按 JWT 有效期），MCP 需要能访问 IAM 网关。
- 改动量：一个 cobra 子命令 + 一个 token 读写，**不动 contrib、不动鉴权链**。

### 方案 B（正式形态，需要先验证一个假设）

IAM 已有 `AccessCredentialService`（个人 AK/SK，权限跟随绑定用户）。给每个员工发一对 AK/SK，MCP 用签名调用。

但 `contrib/authz.Interceptor` 目前只解 JWT，**入站 AK/SK 校验路径尚不存在**。要么在 contrib 增加签名校验拦截器，要么确认 IAM 的 `CheckPermission` 能直接吃签名请求。**这一条我无法只凭仓库代码确认，属于方案里唯一需要先做技术验证的假设。** 建议 M1 期间用半天验证，再决定是否排期。

### 工具清单（7 个工具，1 个 MCP 服务）

| 工具 | 干什么 | 对应 RPC |
|---|---|---|
| `whoami` | 我是谁、当前哪个角色、还能切哪些角色 | `GetMe` |
| `switch_role` | 切角色（一人多角色） | `SwitchRole` |
| `check_ready` | **"我的问题闭环了吗？能开工吗？"** 不传 `task_id` 返回角色整体（任务清单 + 被卡原因 + 可替代任务），传了返回单任务 | `ListMyTasks` / `GetTask` |
| `my_questions` | 待我回答的问题，自带 AI 选项 | `ListMyQuestions` |
| `answer_question` | 选 `option_id`、补 `text`；`evidence` 类必须带 `evidence` | `AnswerQuestion` |
| `raise_question` | 提问并附候选选项；带 `parent_question_id` 即为向上升级，不再单列工具 | `RaiseQuestion` / `EscalateQuestion` |
| `history` | 最近留痕 | `ListEvents` |

**一个 MCP 服务只暴露 7 个工具，不是 7 个 MCP。** 收敛逻辑：`list_my_tasks` 合并进 `check_ready`（本来就是同一个查询的两种粒度），`escalate_question` 合并进 `raise_question`（只差一个 `parent_question_id` 参数）。工具越少，agent 选错的概率越低；每个工具的 schema 也才写得准。

客户端配置（stdio，无第三方依赖的 JSON-RPC 实现）：

```json
{
  "mcpServers": {
    "flow-workbench": {
      "command": "flow-service",
      "args": ["mcp", "-c", "conf/config.yaml"],
      "env": { "FLOW_TOKEN_FILE": "~/.fastarch/flow.token" }
    }
  }
}
```

一次典型对话（员工在 agent 界面里）：

```
员工：我这个任务还能往下做吗
agent → check_ready(task_id=1024) → { state: "blocked", blockers: [...] }
agent → my_questions() → [{ id: 3001, body: "导出是否含归档订单", options: [...] }]
员工：选 A，工单 OPS-2317 已经处理完了
agent → answer_question(question_id=3001, option_id="A", evidence="OPS-2317")
agent → check_ready(task_id=1024) → { state: "ready" }
```

## 7. 控制台（前端）

在 `frontend-service/admin-web/src/flow/` 建一个垂直切片，形状照 `src/sender/`：

- `api/flow.ts`（`request<T>()`，路径 `/flow/...`）、`types/flow.ts`
- `pages/TaskWorkbenchPage.tsx` → 路由 `/flow/tasks`：当前角色徽标 + 任务三态分组（可开工/被卡/已结束），被卡的任务直接展开卡它的问题与选项
- `pages/QuestionBoardPage.tsx` → 路由 `/flow/questions`：待我回答的卡片（AI 选项按钮 + 补充说明）、我已提出的问题及状态、全链路留痕
- `router.tsx` 子树挂到 `app/router.tsx`，`handle.permission` 挂 `flow.task.list` / `flow.question.list`
- 菜单种子在 **flow 自己的库**（`t_menu`，id 从 `3000000000000000001` 起，`path` 必须与路由 path 写死一致），不是 IAM 库
- `vite.config.ts` 加一条 `/flow/` → `:8082` 代理（`bypass` 放过 `text/html` 给 SPA）

## 8. 改动清单

| 位置 | 产物 | 量 |
|---|---|---|
| `idl/proto/flow/` | `member.proto` / `task.proto` / `question.proto` / `log.proto` | 4 文件 |
| `idl/pb/flow/`、`idl/openapiv2/flow/` | `sh ./proto/protoc.sh` 生成，禁止手改 | — |
| `iam-service/pkg/migration/migrations/` | `000017_flow.up.sql` / `.down.sql`：应用 id=3 + `flow.*` 权限码 | 2 文件 |
| `flow-service/` | `main.go` / `cmd/root.go` / `conf` / `server/{grpc,http}.go` / `pkg/{migration,model,service}`，照 sender 复制 | ~15 文件 |
| `flow-service/pkg/service/` | `method_permissions.go`（full method → 码，fail-closed）、`host_hooks.go`、`member/task/question/log_service.go` | ~6 文件 |
| `frontend-service/admin-web/src/flow/` | api / types / 2 页 / router | ~6 文件 |
| `vite.config.ts` | `/flow/` 代理 1 条 | 1 处 |

顺序严格按 README §8 那条链走：**proto → 生成 → model → service → 网关 → 前端 api → 页面 → 路由**，任何一环不跳。

## 9. 里程碑

| 阶段 | 内容 | 验收 | 估时 |
|---|---|---|---|
| M0 | 验证 MCP 身份假设（方案 B 是否可行） | 半天内给出结论 | 0.5 人日 |
| M1 | 契约 + flow-service 骨架 + 5 张表迁移 + authz 接线 + IAM 权限码种子 | `go run . grpc` 起得来，`curl /flow/me` 带 JWT 能返回自己 | 2–3 人日 |
| M2 | 核心 RPC：任务列表（含派生 state）、提问、答题、升级链 | 下列 5 条验收全过 | 2 人日 |
| M3 | MCP 7 工具 + `login` 子命令 | agent 里能完成"提问→选择→解冻"一整轮 | 2 人日 |
| M4 | 前端两页 + 菜单 + 代理 | 浏览器里看到同一份状态 | 2 人日 |

M2 验收（这 5 条过了，功能就算"能实现"）：

1. 提一个问题 → 该任务 `state` 从 `ready` 变 `blocked`，无需任何状态更新代码。
2. 回答该问题 → 立刻变回 `ready`。
3. 升级链：A 问 B、B 转问 C、C 答完 → 父问题自动 `answered`，最早那个任务解冻。
4. 同一条问题重复提交答案 → 返回"已闭环"，不产生第二条答案。
5. `check_ready` 在 agent 里能同时给出"不能开工 + 卡在谁那儿 + 可替代的任务"。
6. `answer_kind='evidence'` 的问题：不带证据 → 3001001 且仍为 `open`；带证据 → 正常闭环，`evidence` / `self_answer` 正确落库。

## 10. 风险与边界

| 风险 | 影响 | 处置 |
|---|---|---|
| MCP 身份（方案 A/B） | 高：影响"确认当前是哪个人"这条核心诉求 | 先 A 后 B，A 不动基础设设施；B 需先验证 |
| 并发闭环 | 中：两人同时答 | `WHERE status='open'` 乐观更新，`RowsAffected=0` 即已闭环 |
| "当前角色"存哪 | 低 | `t_member.current_role_id`，**不进 JWT**——JWT 里的 `applicationId` 是登录锁定控制台的语义（ADR-0007），拿来存工作角色会混淆 |
| 数据边界 | 中 | flow 应用固定 `application_id=3`；MVP 不做跨应用数据归属切换，员工只在 flow 控制台内活动 |
| 升级链无限套娃 | 低 | 限制深度 ≤ 3，超过直接提给老板角色 |
| 姓名快照过期 | 低 | 登录时刷新 `t_member.name`，展示层不做实时校验 |
| 自问自答（一人多角色） | 中：指标失真、事情没动 | 服务端校验 `answered_by != asked_by`；例外写 `self_answer=1` 单独统计 |
| 证据缺失或伪造 | 中 | 缺失由 3001001 硬拦；伪造无法在库内证伪，只能靠证据链接抽检 + 闭环后任务无进展的告警回查 |

**明确不做的事**：

- 不引入 Temporal / Camunda / Zeebe 等工作流引擎——流程在 `t_work_role` 里，引擎只会多一个真相源。
- 不做可视化流程编排器。改流程 = 改种子数据 + 发版，一期够用。
- 不把 `blocked` 存进 `t_task`。
- 不让 MCP 直连 MySQL——绕过 authz 和留痕，MCP 会变成第二个真相源。
- 一期不做"问题提给某人就给他发消息"，二期用 sender-service 的 `SendMessage` 走 gRPC 补上。

## 11. 与现有 ADR 的关系

- **ADR-0003**：契约按服务拆，`flow.v1` 独立 proto、独立网关前缀 `/flow/`，与 sender 同构。✅
- **ADR-0005**：入站判权只认 IAM 的 `ok`，flow 不自建判权。MCP 也必须走这条链，不能自带身份。✅
- **ADR-0007/0008**：登录后锁定控制台、数据范围独立于控制台。flow 作为第三个控制台注册进 `CONSOLE_REGISTRY`，`app_console=flow`。✅
- **宪法 V**：状态派生而非复制，直接对应 §4。✅
- **宪法 XIV**：动作类接口用 `POST /资源/{id}/动作`，错误码 3001xxx，审计字段服务端注入。✅
