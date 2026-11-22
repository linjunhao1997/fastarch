# CICD Phase 2 技术方案

- 版本：v0.1
- 日期：2026-11-22
- 角色：架构师（arch）
- 上游：`02-feature-design.md`、`03-acceptance-criteria.md`（任务 #55）
- 目标：给 dev 一份可直接执行的设计，包含深模块接口、数据迁移、认证/CSRF、Webhook 状态机与测试 seam。

## 1. 设计原则

沿用 Phase 1 的深模块思路：

- `release.Manager` 仍是发布控制面，对外只暴露动作；Webhook 只是新增一个调用 `CreateRun` 的入口。
- 新增两个深模块，把复杂逻辑收在接口后面：
  - `pkg/auth`：IAM JWT 校验、身份与权限计算、Cookie/CSRF 会话。接口只有 `Verify`、`Authenticate`、`Issue`、`Clear`、`CSRFOK`。
  - `pkg/gitwebhook`：来源识别、验签、payload 解析、仓库/分支过滤、版本生成。接口只有 `Parse`。
- `server` 只做 HTTP 编排：读请求 → 调模块 → 写响应/审计，不把验签或 JWT 细节散在 handler 里。
- 测试跨模块接口，不测内部私有函数。

## 2. 组件与依赖

```
server (HTTP)
 ├─ auth.Service ── jwt.Verify ── IAM JWT
 │      └─ iam.Client (password-auth HTTP)
 ├─ gitwebhook.Parser (HMAC / token / payload)
 ├─ release.Manager (CreateRun / PipelineByCode / webhook events)
 └─ web (index.html + login.html)
```

- 新依赖仅 `github.com/golang-jwt/jwt/v5`（IAM 已在用同版本，模块缓存可用）。
- 不引入 session 存储：会话就是 IAM access token 放在 HttpOnly Cookie，服务端无状态；token 过期即失效。

## 3. 配置

`conf/config.yaml` 新增：

```yaml
iam:
  enabled: true
  base_url: "http://127.0.0.1:8080"
  app_code: "cicd"
  app_id: 1795311703273831832
  jwt_secret: "12345678"          # 与 IAM 共享；生产应换非对称或 KMS
  approver_usernames:
    - cicd_admin
    - admin
  basic_fallback: true
  cookie_secure: false
  session_cookie: "cicd_session"
  csrf_cookie: "cicd_csrf"
```

结构体：

```go
type IAMConfig struct {
    Enabled           bool
    BaseURL           string
    AppCode           string
    AppID             int64
    JWTSecret         string
    ApproverUsernames []string
    BasicFallback     bool
    CookieSecure      bool
    SessionCookie     string
    CSRFCOOKIE        string
}
```

- `app_id` 继续用 int64；YAML 数字直接解析。
- 启动校验：`enabled=true` 时 `base_url/app_code/app_id/jwt_secret` 不能为空，否则 fail-fast。
- `basic_fallback=true` 启动日志打印 WARN。

## 4. `pkg/auth` 深模块

### 4.1 接口

```go
type Identity struct {
    UserID      string `json:"user_id"`
    Username    string `json:"username"`
    IsAdmin     bool   `json:"is_admin"`
    CanRun      bool   `json:"can_run"`
    CanApprove  bool   `json:"can_approve"`
    AuthMode    string `json:"auth_mode"` // iam | bearer | basic
}

type Service struct { /* verifier config, cookie names */ }

func New(cfg conf.IAMConfig) *Service
func (s *Service) VerifyToken(token string) (*Identity, error)
func (s *Service) IdentityFromRequest(r *http.Request) (*Identity, error) // Cookie/Bearer
func (s *Service) Issue(w http.ResponseWriter, token string)
func (s *Service) Clear(w http.ResponseWriter)
func (s *Service) CSRFOK(r *http.Request) bool
```

错误：

```go
var ErrUnauthorized = errors.New("unauthorized")
var ErrNoAdmission   = errors.New("no admission")
var ErrCSRF          = errors.New("csrf")
```

### 4.2 JWT 校验

- 使用 `jwt.ParseWithClaims(token, &Claims{}, keyFunc)`。
- `keyFunc` 只接受 `*jwt.SigningMethodHMAC` 且 `Alg == HS256`，拒绝 `none`/RS 混淆。
- 选项：`jwt.WithExpirationRequired()`、`jwt.WithLeeway(30*time.Second)`、`jwt.WithValidMethods([]string{"HS256"})`。
- claims 字段镜像 IAM：`userId`、`username`、`isAdmin`、`admittedAppIds`、`exp`、`nbf`。
- 准入：`isAdmin == true` 视为放行；否则 `admittedAppIds` 必须含 `cfg.AppID`。缺失 → `ErrNoAdmission`。
- `CanRun`：准入通过即 true；`CanApprove`：`isAdmin` 或用户名在 `approver_usernames`（大小写不敏感）。
- 校验后构造 `Identity`，`AuthMode` 由调用方填 `iam`/`bearer`。

### 4.3 会话 Cookie 与 CSRF

登录成功：

```go
http.SetCookie(w, &http.Cookie{
  Name: cfg.SessionCookie, Value: token, Path: "/", HttpOnly: true,
  SameSite: http.SameSiteLaxMode, Secure: cfg.CookieSecure, MaxAge: 1800,
})
http.SetCookie(w, &http.Cookie{
  Name: cfg.CSRFCookie, Value: randomHex(32), Path: "/", HttpOnly: false,
  SameSite: http.SameSiteLaxMode, Secure: cfg.CookieSecure, MaxAge: 1800,
})
```

- CSRF 校验：Cookie 模式且方法为 POST/PUT/PATCH/DELETE 时，取 `X-CSRF-Token` 与 `cicd_csrf` 做 `subtle.ConstantTimeCompare`。
- Bearer 模式不校验 CSRF；Webhook 走独立验签。
- 退出：两个 Cookie 都 `MaxAge:-1` 清除。
- Token 过期由 JWT 校验拒绝；浏览器下次请求被 302 到登录页。

### 4.4 Basic 兜底

- `iam.enabled=false` 或 `basic_fallback=true` 且请求带 Basic 时，使用 Phase 1 的 `Server.Username/Password` 常量时间比较。
- 身份固定 `Username=cfg.Server.Username`、`AuthMode=basic`、`CanRun/CanApprove=true`、`IsAdmin=true`。
- 仅建议本机回环；Phase 3 移除。

### 4.5 IAM HTTP 客户端

`pkg/iam/client.go`：

```go
type Client struct { baseURL, appCode string; http *http.Client }
func (c *Client) PasswordAuth(ctx context.Context, identifier, password string) (string, error)
```

- `POST {base}/authentication/password-auth`，body `{"identifier":..,"password":..}`，header `Content-Type: application/json`、`x-fa-app-code: appCode`。
- 200 解析 `accessToken`；空 token 视为 502。
- IAM 401/403 → `ErrInvalidCredentials`（不区分账号不存在/密码错）。
- 网络错误/5xx → `ErrIAMUnavailable`，页面提示 502。
- 客户端超时 10s，不跟随重定向。

## 5. `pkg/gitwebhook` 深模块

### 5.1 接口

```go
type Provider string // github | gitlab

type Event struct {
    Provider   Provider
    Kind       string // push | ping
    Repo       string
    Ref        string
    Branch     string
    Tag        string
    CommitSHA  string
    Version    string
    RawHash    string
}

func Detect(r *http.Request) Provider
func Parse(provider Provider, secret string, headers http.Header, body []byte) (*Event, error)
```

错误：

```go
ErrBadSignature, ErrUnsupportedProvider, ErrBadPayload
```

### 5.2 验签

- GitHub：`X-Hub-Signature-256` 形如 `sha256=<hex>`；HMAC-SHA256(secret, raw body)，`hmac.Equal` 常量时间比较。兼容 `X-Hub-Signature`（sha1）但默认要求 sha256。
- GitLab：`X-Gitlab-Token` 与 secret 常量时间比较。
- 两者 secret 为空时返回 `ErrBadSignature`，上层记 `webhook_not_configured` 并 404（不暴露细节）。
- 请求体由 `http.MaxBytesReader(w, r.Body, 1<<20)` 读取；超限 → `413`。

### 5.3 解析与过滤

GitHub push payload 取：

- `ref`、`after`、`repository.full_name`、`head_commit.id`（tag 删除时 `after` 全 0）。
- `X-GitHub-Event` 为 `ping` 时 `Kind=ping`，直接返回，不触发。
- tag：`ref` 以 `refs/tags/` 开头 → `Tag=strings.TrimPrefix`，`Version=tag`（过 `versionRe`，非法则回退 commit）。
- branch：`refs/heads/<branch>`；`Branch=<branch>`。
- commit：`CommitSHA=after`（为空取 `head_commit.id`）；`Version="sha-"+sha[:7]`。

GitLab push payload 取：

- `ref`、`after`、`project.path_with_namespace`、`checkout_sha`。
- `X-Gitlab-Event` 为 `Push Hook`；`object_kind=push`。
- tag/branch/commit 规则同上。

过滤由 server 用 pipeline 字段判定（保证 gitwebhook 不依赖数据库）：

- 仓库：规范化后比较（去 `https://`、`git@`、`.git`、末尾 `/`，小写）；配置为空 → 拒绝（`repo_not_configured`）。
- 分支：`branch_filter` 逗号分隔，支持精确值与 `*`；tag 不受分支过滤。
- 版本：tag 优先；否则 `sha-<7>`；过 `release` 的 `versionRe`。

### 5.4 触发流程

```
verify → parse → ping? 200 pong
      → repo match? no → 202 ignored + event
      → branch match? no → 202 ignored + event
      → version empty? → 202 ignored + event
      → mgr.CreateRun(pipeline, env, version, "webhook:"+provider)
          ErrEnvBusy → 409 + event conflict
          other error → 500 + event error
      → 202 accepted + event accepted
```

- 审计写入必须在返回前完成；写失败只记日志，不改变发布结果。
- `payload_hash = sha256(body)` 十六进制，不存 body。
- 事件表字段见 §6。

## 6. 数据模型与迁移

`pkg/model/model.go`：

- `Pipeline` 增字段：
  - `RepoURL string`、`BranchFilter string`、`WebhookSecret string`（`json:"-"`）、`VersionStrategy string`、`WebhookEnvironment string`。
- 新增 `WebhookEvent`：

```go
type WebhookEvent struct {
    ID          int64
    PipelineID  int64
    Provider    string
    Event       string
    Repo        string
    Ref         string
    Branch      string
    Tag         string
    CommitSHA   string
    Version     string
    RunID       int64
    Status      string // accepted | ignored | rejected | conflict | error
    Message     string
    PayloadHash string
    CreateTime  time.Time
}
```

迁移 `000003_phase2.sql`：

```sql
ALTER TABLE t_pipeline ADD COLUMN repo_url VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE t_pipeline ADD COLUMN branch_filter VARCHAR(255) NOT NULL DEFAULT 'main';
ALTER TABLE t_pipeline ADD COLUMN webhook_secret VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE t_pipeline ADD COLUMN version_strategy VARCHAR(32) NOT NULL DEFAULT 'commit';
ALTER TABLE t_pipeline ADD COLUMN webhook_environment VARCHAR(64) NOT NULL DEFAULT 'dev';
CREATE TABLE t_webhook_event (...);
UPDATE t_pipeline SET repo_url='github.com/linjunhao1997/fastarch', webhook_secret='<phase2-local-secret>' WHERE code='demo-web';
```

- 迁移前备份 `cd_dev`；`ALTER` 失败即回滚整个事务（迁移器已按事务执行）。
- 索引：`idx_webhook_pipeline_time (pipeline_id, create_time)`、`idx_webhook_status`。

## 7. `release.Manager` 新增接口

```go
func (m *Manager) PipelineByCode(code string) (*model.Pipeline, error)
func (m *Manager) WebhookEvents(limit int) ([]model.WebhookEvent, error)
func (m *Manager) RecordWebhookEvent(e *model.WebhookEvent) error
```

- `PipelineByCode` 只按 code 查，不要求 enabled（Webhook 触发时 `CreateRun` 会再校验 enabled）。
- `WebhookEvents` limit 默认 20、上限 100，按 `id DESC`。
- `RecordWebhookEvent` 单条插入；失败返回 error 供 server 记日志。
- 不在 Manager 里做验签，避免把 HTTP 语义带进发布模块。

## 8. HTTP 路由与中间件顺序

```
GET  /healthz                      public
GET  /login                        public（已登录 302 /）
POST /auth/login                   public
POST /auth/logout                  auth + CSRF
POST /api/webhooks/git/{pipeline}  webhook 独立验签
GET  /api/me                       auth
GET  /api/overview ...             auth
POST /api/runs                     auth + can_run + CSRF(cookie)
POST /api/runs/{id}/approve|reject auth + can_approve + CSRF(cookie)
POST /api/environments/{code}/rollback auth + can_run + CSRF(cookie)
GET  /                             auth（页面未登录 302）
```

中间件：

1. `securityHeaders`（`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: same-origin`）。
2. `authMiddleware`：public 直接放行；Webhook 直接放行；否则解析 Cookie/Bearer/Basic。
3. 页面路径无身份 → 302 `/login?next=<escaped path>`；API 无身份 → 401 JSON。
4. 身份注入 context；`/api/me` 直接输出。
5. `requireRun` / `requireApprove` 在具体 handler 入口判断，返回 403。
6. CSRF 在 `authMiddleware` 内对 Cookie 模式的 unsafe 方法校验；`/auth/login` 是 public 不校验。

## 9. 登录页与控制台

- 新增 `web/login.html` + `web.Login()` embed；`Server.New` 同时加载两份 HTML。
- `/login` GET 若已有有效身份 → 302 `/`；否则渲染登录页。
- 登录页表单 `method=post action=/auth/login`，隐藏 `next`；错误用 `?error=` 或直接渲染带错误文案的 HTML（避免把错误写进 URL 被日志采集）。
- 控制台启动时 `fetch('/api/me')`：
  - 401 → `location.href='/login?next='+encodeURIComponent(location.pathname)`；
  - 成功 → 顶栏渲染用户名/退出；保存 `can_approve`。
- 所有 `fetch` 写请求统一加 `X-CSRF-Token`（从 `cicd_csrf` Cookie 读）。
- 审批按钮按 `can_approve` 控制；服务端仍二次校验。
- 流水线卡片渲染 `repo_url/branch_filter/version_strategy` 与 Webhook URL；`webhook_secret` 永不进入 JSON，页面只根据「是否有 secret」显示已配置（API 可返回 `webhook_configured: true` 派生字段，不返回 secret）。

## 10. 错误映射

| 场景 | HTTP | code |
| --- | --- | --- |
| 未登录 API | 401 | `unauthorized` |
| 未接入应用 | 403 | `no_admission` |
| 非审批人 | 403 | `forbidden` |
| CSRF 缺失/不符 | 403 | `csrf_failed` |
| Webhook 验签失败 | 401 | `bad_signature` |
| Webhook 未配置 | 404 | `webhook_not_configured` |
| Webhook 忽略 | 202 | `ignored` |
| Webhook 环境忙 | 409 | `conflict` |
| 请求体超限 | 413 | `payload_too_large` |
| IAM 不可达 | 502 | `iam_unavailable` |

## 11. 测试 seam

- `pkg/auth`：`VerifyToken` 是主 seam。用 `jwt.NewWithClaims` 生成合法/过期/错签名/无准入/管理员 token；断言 Identity 与错误。
- `pkg/gitwebhook`：`Parse` 是主 seam。用固定 body + 计算 HMAC/Token；覆盖 GitHub/GitLab、push/tag/ping、错签名、错 payload。
- `pkg/iam`：`PasswordAuth` 用 `httptest.Server` 模拟 200/401/500/空 token。
- `server`：用 sqlite 内存库 + fake runner（Phase 1 已有测试模式）；通过 `httptest` 发请求验证 302/401/403/CSRF/Webhook 事件落库。
- 手工集成：真实 IAM + MySQL + wslc，按 26 条 AC 跑。

## 12. 实施顺序

1. 依赖与配置、迁移、模型。
2. `pkg/auth` + `pkg/iam` + 单测。
3. `pkg/gitwebhook` + 单测。
4. `release.Manager` 新接口 + 测试。
5. `server` 路由/中间件/登录/Webhook/审计。
6. `web/login.html` + `index.html` 改造。
7. 构建、单测、真实集成、UI 测试、文档。

## 13. 风险与对策

- **JWT secret 硬编码**：Phase 2 沿用 IAM 本地 secret；生产必须换成配置注入/KMS，禁止入库。
- **Cookie 无 Secure**：本机 HTTP 只能关闭；上公网前必须开 TLS 并置 `cookie_secure=true`。
- **Webhook 重放**：本期接受重复触发；后续加 `(pipeline_id, commit_sha)` 去重窗口。
- **IAM 单点**：登录依赖 IAM；保留 Basic 兜底并监控 IAM 健康。
- **迁移不可逆**：上线前备份；新增列均有默认值，旧代码可继续读。
- **审计写入失败**：只记日志，不阻塞触发；监控日志关键字 `webhook audit failed`。
