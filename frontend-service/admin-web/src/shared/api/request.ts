export class UnauthorizedError extends Error {
  constructor(message?: string) {
    super(message || '请重新登录');
    this.name = 'UnauthorizedError';
  }
}

export class ApiError extends Error {
  readonly status: number;
  /** 网关回写的 W3C trace-id；拿这个号能在网关/服务端日志里定位同一次请求。 */
  readonly traceId: string;

  constructor(message: string, status: number, traceId = '') {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.traceId = traceId;
  }
}

/** 最近请求的诊断记录（内存环形缓冲，F12 里 `__fastarchTraces()` 可查）。 */
export interface RequestTrace {
  method: string;
  url: string;
  status: number;
  durationMs: number;
  traceId: string;
  at: string;
}

const RECENT_LIMIT = 50;
const recentTraces: RequestTrace[] = [];

export function recentRequestTraces(): RequestTrace[] {
  return [...recentTraces];
}

/** 从响应头 traceparent 里取 trace-id 段（格式 00-<trace>-<span>-<flags>）。 */
function traceIdFromResponse(response: Response): string {
  const value = response.headers.get('traceparent');
  if (!value) return '';
  const parts = value.trim().split('-');
  return parts.length === 4 && parts[1].length === 32 ? parts[1] : '';
}

/** 网关未回 trace（请求没到网关/网关未启用）时返回空串，调用方自行降级。 */
function recordTrace(entry: RequestTrace): void {
  recentTraces.unshift(entry);
  if (recentTraces.length > RECENT_LIMIT) recentTraces.length = RECENT_LIMIT;
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  headers?: Record<string, string>;
  /**
   * 兼容保留：token 已统一走 HttpOnly Cookie，浏览器自动携带，前端不再控制。
   * 保留字段避免调用方改动；登录接口仍传 true 以表达语义。
   */
  skipToken?: boolean;
  /**
   * 不带数据范围头。自描述接口（profile / my-permissions / my-menu-tree）按登录态
   * 返回，不按数据归属过滤；若携带陈旧 namespaceCode 会被准入校验拒绝，导致启动死锁。
   */
  skipDataScope?: boolean;
}

/**
 * 登录态 token 由 IAM 以 HttpOnly authorization Cookie 下发，浏览器自动携带；
 * 前端 JS 不再持有 bearer token，消除 XSS 窃取令牌的风险。
 */

function extractErrorMessage(data: unknown): string {
  if (data && typeof data === 'object') {
    const errorData = data as { message?: unknown; error?: unknown; msg?: unknown };
    if (typeof errorData.message === 'string') return errorData.message;
    if (typeof errorData.msg === 'string') return errorData.msg;
    if (typeof errorData.error === 'string') return errorData.error;
  }
  return '';
}

/** 当前数据范围 namespace code（由 DataScopeProvider 设置，模块级避免循环依赖）。 */
let currentDataScopeCode = '';
const DATA_SCOPE_STORAGE_KEY = 'data_scope_namespace_code';

export function setRequestDataScope(code: string): void {
  currentDataScopeCode = code;
}

/** 登录/登出时清空范围：避免上一会话的 namespaceCode 撞进新用户的准入集合。 */
export function clearRequestDataScope(): void {
  currentDataScopeCode = '';
  try {
    localStorage.removeItem(DATA_SCOPE_STORAGE_KEY);
  } catch {
    // ignore
  }
}

function resolveDataScopeCode(): string {
  if (currentDataScopeCode) return currentDataScopeCode;
  try {
    return localStorage.getItem(DATA_SCOPE_STORAGE_KEY) ?? '';
  } catch {
    return '';
  }
}

/**
 * IAM 管理域的管理范围 app code（ADR-0008/0010 数据范围双轨）：
 * 账号/角色/权限码/凭证按 X-Fa-App-Code → dataAppId 隔离，由 IAM 控制台内的
 * 「管理范围」下拉显式选择（无默认落地应用）；超管不选择、不下发（ADR-0009）。
 */
let currentAppScopeCode = '';
const APP_SCOPE_STORAGE_KEY = 'data_scope_app_code';

export function setRequestAppScope(code: string): void {
  currentAppScopeCode = code;
}

/** 登录/登出时清空管理范围：避免上一会话的 appCode 撞进新用户的接入集合。 */
export function clearRequestAppScope(): void {
  currentAppScopeCode = '';
  try {
    localStorage.removeItem(APP_SCOPE_STORAGE_KEY);
  } catch {
    // ignore
  }
}

function resolveAppScopeCode(): string {
  if (currentAppScopeCode) return currentAppScopeCode;
  try {
    return localStorage.getItem(APP_SCOPE_STORAGE_KEY) ?? '';
  } catch {
    return '';
  }
}

export async function request<T>(endpoint: string, options: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, headers = {}, skipToken = false, skipDataScope = false } = options;

  const defaultHeaders: Record<string, string> = {
    'Content-Type': 'application/json',
  };
  // 数据范围信号（ADR-0010）：服务端校验 ∈ namespace 准入集合后才作为数据归属。
  // skipToken（登录）/ skipDataScope（自描述接口）不带，避免陈旧 namespaceCode 撞准入集合。
  const scopeCode = skipToken || skipDataScope ? '' : resolveDataScopeCode();
  if (scopeCode) {
    defaultHeaders['X-Fa-Namespace-Code'] = scopeCode;
  }
  // IAM 管理域数据范围（ADR-0008/0010 双轨）：X-Fa-App-Code 由 IAM 入站校验
  // ∈ 接入集合后注入 dataAppId；未选择时不注入，后端 fail-closed。
  // 调用方显式传入的 headers（如 home/flow 的功能判权头）优先级更高。
  const appScopeCode = skipToken || skipDataScope ? '' : resolveAppScopeCode();
  if (appScopeCode) {
    defaultHeaders['X-Fa-App-Code'] = appScopeCode;
  }

  const startedAt = performance.now();
  let response: Response;
  try {
    response = await fetch(endpoint, {
      method,
      headers: { ...defaultHeaders, ...headers },
      body: body ? JSON.stringify(body) : undefined,
      credentials: 'include',
    });
  } catch (e) {
    // 请求没到网关（断网/连接被拒），没有 trace-id；记一条 status=0 供按时间反查。
    recordTrace({
      method, url: endpoint, status: 0, durationMs: Math.round(performance.now() - startedAt),
      traceId: '', at: new Date().toISOString(),
    });
    throw e;
  }
  const traceId = traceIdFromResponse(response);
  const durationMs = Math.round(performance.now() - startedAt);

  let data: unknown = {};
  try {
    data = await response.json();
  } catch (e) {
    console.warn("[request] Failed to parse JSON response:", e);
  }

  // 错误统一走 HTTP 状态码：grpc-gateway 把 gRPC 错误转成非 2xx，
  // body 形如 {"code":<grpc状态码>,"message":"...","details":[ErrorInfo...]}
  if (!response.ok) {
    const serverMessage = extractErrorMessage(data);

    if (response.status === 401) {
      if (!skipToken) {
        // 统一登录：所有控制台的 401 都回 IAM 登录页，登录后再选控制台。
        // redirect 保留站内原路径，便于登录后回到深链接（由控制台选择页转发）。
        const redirectPath = encodeURIComponent(window.location.pathname + window.location.search);
        window.location.assign(`/login?redirect=${redirectPath}`);
      }
      // 使用服务器返回的错误消息，如果没有则使用默认消息
      throw new UnauthorizedError(serverMessage || undefined);
    }

    const errorMessage = serverMessage || `HTTP ${response.status} Error`;
    recordTrace({
      method, url: endpoint, status: response.status, durationMs, traceId, at: new Date().toISOString(),
    });
    throw new ApiError(errorMessage, response.status, traceId);
  }

  recordTrace({
    method, url: endpoint, status: response.status, durationMs, traceId, at: new Date().toISOString(),
  });
  return data as T;
}

export interface Page {
  total: number;
  currentPage: number;
  pageSize: number;
  totalPages: number;
}

// 排查入口：F12 控制台执行 __fastarchTraces() 查看最近 50 条请求与 trace-id，
// 便于把「页面报错」和「网关/服务端日志」对上号。
if (typeof window !== 'undefined') {
  (window as unknown as { __fastarchTraces?: () => RequestTrace[] }).__fastarchTraces =
    recentRequestTraces;
}