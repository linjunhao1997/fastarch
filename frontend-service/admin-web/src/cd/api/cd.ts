/**
 * cd 管控面 API（cd.v1，网关前缀 /cd）。
 *
 * 普通调用复用 shared/api/request（fetch + JSON）；日志与镜像构建是 grpc-gateway 的
 * 服务端流（chunked，逐条 JSON），这里提供 streamJson 逐条回调解析。
 */
import { ApiError, UnauthorizedError, request } from '@/shared/api/request';
import type {
  BuildImageRequest,
  ClusterSummary,
  Container,
  ContainerDetail,
  CreateRunRequest,
  CreateWorkloadRequest,
  DictItem,
  DictType,
  ExecResult,
  K8sEvent,
  ListClustersResponse,
  ListContainersResponse,
  ListEnvironmentsResponse,
  ListGitBranchesResponse,
  ListGitReposResponse,
  ListImagesResponse,
  ListPipelinesResponse,
  ListPodsResponse,
  ListRunsResponse,
  ListWebhookEventsResponse,
  ListWorkloadsParams,
  ListWorkloadsResponse,
  Namespace,
  Node,
  Notification,
  Pipeline,
  PipelineInput,
  Pod,
  ReleaseOverview,
  Run,
  RunDetail,
  UpdateWorkloadSpecRequest,
  Workload,
  WorkloadManifest,
  WorkloadSpec,
} from '@/cd/types/cd';

const query = (base: string, params: Record<string, string | number | boolean | undefined>) => {
  const sp = new URLSearchParams();
  Object.entries(params).forEach(([k, v]) => {
    if (v === undefined || v === '' || v === null) return;
    sp.set(k, String(v));
  });
  const s = sp.toString();
  return s ? `${base}?${s}` : base;
};

const enc = encodeURIComponent;

/**
 * 解析服务端流的响应体：按大括号配对切出完整 JSON 值后逐条回调。
 * grpc-gateway 的流既可能是「一行一条」，也可能连续拼接，这里统一按配对方括号处理。
 */
function feedJson<T>(buffer: string, onMessage: (msg: T) => void, flush: boolean): string {
  let rest = buffer;
  for (;;) {
    const start = rest.search(/[{[]/);
    if (start < 0) {
      return flush ? '' : rest;
    }
    rest = rest.slice(start);
    let depth = 0;
    let inString = false;
    let escaped = false;
    let end = -1;
    for (let i = 0; i < rest.length; i += 1) {
      const ch = rest[i];
      if (inString) {
        if (escaped) escaped = false;
        else if (ch === '\\') escaped = true;
        else if (ch === '"') inString = false;
        continue;
      }
      if (ch === '"') {
        inString = true;
      } else if (ch === '{' || ch === '[') {
        depth += 1;
      } else if (ch === '}' || ch === ']') {
        depth -= 1;
        if (depth === 0) {
          end = i + 1;
          break;
        }
      }
    }
    if (end < 0) {
      return flush ? '' : rest;
    }
    const chunk = rest.slice(0, end);
    rest = rest.slice(end);
    try {
      const parsed = JSON.parse(chunk) as { result?: T; error?: { message?: string; code?: number } };
      if (parsed && typeof parsed === 'object' && parsed.error) {
        throw new ApiError(parsed.error.message || '流式请求失败', 500);
      }
      // grpc-gateway 的流式帧统一包在 {"result": ...} 里，解包后再交给调用方。
      if (parsed && typeof parsed === 'object' && 'result' in parsed && parsed.result) {
        onMessage(parsed.result);
      }
    } catch (e) {
      if (e instanceof ApiError) throw e;
      console.warn('[cd] 跳过无法解析的流片段', chunk, e);
    }
  }
}

async function streamJson<T>(
  endpoint: string,
  onMessage: (msg: T) => void,
  signal?: AbortSignal,
): Promise<void> {
  const response = await fetch(endpoint, {
    method: 'GET',
    headers: { Accept: 'application/json' },
    credentials: 'include',
    signal,
  });
  if (!response.ok) {
    let message = `HTTP ${response.status} Error`;
    try {
      const data = (await response.json()) as { message?: string };
      if (data?.message) message = data.message;
    } catch {
      // ignore
    }
    if (response.status === 401) {
      const redirect = encodeURIComponent(window.location.pathname + window.location.search);
      window.location.assign(`/login?redirect=${redirect}`);
      throw new UnauthorizedError(message);
    }
    throw new ApiError(message, response.status);
  }
  if (!response.body) throw new ApiError('当前浏览器不支持流式响应', 500);

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    buffer = feedJson<T>(buffer, onMessage, false);
  }
  buffer += decoder.decode();
  feedJson<T>(buffer, onMessage, true);
}

/** 把 [start,end] 视为同一条流的片段，供调用方按需取消 */
export interface StreamHandle {
  abort: () => void;
  done: Promise<void>;
}

function startStream<T>(endpoint: string, onMessage: (msg: T) => void): StreamHandle {
  const controller = new AbortController();
  const done = streamJson<T>(endpoint, onMessage, controller.signal).catch((e) => {
    if (controller.signal.aborted) return;
    throw e;
  });
  return { abort: () => controller.abort(), done };
}

export const containerApi = {
  list: (all: boolean, keyword = '') =>
    request<ListContainersResponse>(
      query('/cd/containers', { all, keyword }),
    ),
  detail: (id: string) => request<ContainerDetail>(`/cd/containers/${enc(id)}`),
  start: (id: string) => request<void>(`/cd/containers/${enc(id)}/start`, { method: 'POST' }),
  stop: (id: string) => request<void>(`/cd/containers/${enc(id)}/stop`, { method: 'POST' }),
  restart: (id: string) => request<void>(`/cd/containers/${enc(id)}/restart`, { method: 'POST' }),
  remove: (id: string, force = false) =>
    request<void>(query(`/cd/containers/${enc(id)}`, { force }), { method: 'DELETE' }),
  logs: (
    id: string,
    opts: { tail: number; follow: boolean; timestamps?: boolean; stream?: string },
    onLine: (line: { stream: string; line: string }) => void,
  ) =>
    startStream(
      query(`/cd/containers/${enc(id)}/logs`, {
        tail: opts.tail,
        follow: opts.follow,
        timestamps: opts.timestamps ?? false,
        stream: opts.stream,
      }),
      onLine,
    ),
  exec: (id: string, command: string[], timeoutSeconds = 60) =>
    request<ExecResult>(`/cd/containers/${enc(id)}/exec`, {
      method: 'POST',
      body: { command, timeoutSeconds },
    }),
  images: (danglingOnly = false, keyword = '') =>
    request<ListImagesResponse>(query('/cd/images', { dangling_only: danglingOnly, keyword })),
  removeImage: (id: string, force = false) =>
    request<void>(query(`/cd/images/${enc(id)}`, { force }), { method: 'DELETE' }),
  /** 构建镜像：流式构建日志，返回句柄以便取消/等待 */
  build: (body: BuildImageRequest, onLine: (line: { line: string }) => void) => {
    const controller = new AbortController();
    const done = fetch('/cd/images/build', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      credentials: 'include',
      body: JSON.stringify(body),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          let message = `HTTP ${response.status} Error`;
          try {
            const data = (await response.json()) as { message?: string };
            if (data?.message) message = data.message;
          } catch {
            // ignore
          }
          if (response.status === 401) {
            const redirect = encodeURIComponent(window.location.pathname + window.location.search);
            window.location.assign(`/login?redirect=${redirect}`);
            throw new UnauthorizedError(message);
          }
          throw new ApiError(message, response.status);
        }
        if (!response.body) throw new ApiError('当前浏览器不支持流式响应', 500);
        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        for (;;) {
          const { done: finished, value } = await reader.read();
          if (finished) break;
          buffer += decoder.decode(value, { stream: true });
          buffer = feedJson(buffer, onLine, false);
        }
        buffer += decoder.decode();
        feedJson(buffer, onLine, true);
      })
      .catch((e) => {
        if (controller.signal.aborted) return;
        throw e;
      });
    return { abort: () => controller.abort(), done };
  },
};

export const dictApi = {
  /** 按字典类型 code 取启用中的字典项：先按 code 找类型，再按 type_id 取项。 */
  async items(code: string): Promise<DictItem[]> {
    const types = await request<{ types?: DictType[] }>(
      query('/cd/dict/types', { keyword: code, page_size: 100 }),
    );
    const t = (types.types ?? []).find((x) => x.code === code);
    if (!t) return [];
    const res = await request<{ items?: DictItem[] }>(
      query('/cd/dict/items', { type_id: t.id, page_size: 200 }),
    );
    return (res.items ?? [])
      .filter((i) => i.status === 'enabled')
      .sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0));
  },
};

export const clusterApi = {
  list: () => request<ListClustersResponse>('/cd/clusters'),
  summary: (cluster: string) =>
    request<ClusterSummary>(`/cd/clusters/${enc(cluster)}/summary`),
  namespaces: (cluster: string) =>
    request<{ items: Namespace[] }>(`/cd/clusters/${enc(cluster)}/namespaces`),
  nodes: (cluster: string) => request<{ items: Node[] }>(`/cd/clusters/${enc(cluster)}/nodes`),
  workloads: ({ cluster, namespace, kind }: ListWorkloadsParams) =>
    request<ListWorkloadsResponse>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads`, { kind }),
    ),
  createWorkload: (cluster: string, namespace: string, body: CreateWorkloadRequest) =>
    request<Workload>(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads`, {
      method: 'POST',
      body,
    }),
  scaleWorkload: (
    cluster: string,
    namespace: string,
    name: string,
    replicas: number,
    kind?: string,
  ) =>
    request<Workload>(
      `/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads/${enc(name)}/scale`,
      { method: 'POST', body: { replicas, kind } },
    ),
  restartWorkload: (cluster: string, namespace: string, name: string, kind?: string) =>
    request<void>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads/${enc(name)}/restart`, { kind }),
      { method: 'POST' },
    ),
  deleteWorkload: (cluster: string, namespace: string, name: string, kind?: string) =>
    request<void>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads/${enc(name)}`, { kind }),
      { method: 'DELETE' },
    ),
  /** 期望状态的读与写：写只改 cd 里的登记，不直接 apply 集群。 */
  workloadSpec: (cluster: string, namespace: string, name: string, kind?: string) =>
    request<WorkloadSpec>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads/${enc(name)}/spec`, { kind }),
    ),
  updateWorkloadSpec: (
    cluster: string,
    namespace: string,
    name: string,
    body: UpdateWorkloadSpecRequest,
  ) =>
    request<WorkloadSpec>(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads/${enc(name)}/spec`, {
      method: 'PUT',
      body,
    }),
  /** 期望 YAML（cd 按 t_workload_spec 渲染）与实际 YAML（集群对象）对照。 */
  workloadManifest: (cluster: string, namespace: string, name: string, kind?: string) =>
    request<WorkloadManifest>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/workloads/${enc(name)}/manifest`, { kind }),
    ),
  pods: (cluster: string, namespace: string, workload?: string) =>
    request<ListPodsResponse>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/pods`, { workload }),
    ),
  deletePod: (cluster: string, namespace: string, name: string) =>
    request<void>(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/pods/${enc(name)}`, {
      method: 'DELETE',
    }),
  podLogs: (
    cluster: string,
    namespace: string,
    name: string,
    opts: { tail: number; follow: boolean; container?: string; timestamps?: boolean },
    onLine: (line: { stream: string; line: string }) => void,
  ) =>
    startStream(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/pods/${enc(name)}/logs`, {
        tail: opts.tail,
        follow: opts.follow,
        container: opts.container,
        timestamps: opts.timestamps ?? false,
      }),
      onLine,
    ),
  execPod: (
    cluster: string,
    namespace: string,
    name: string,
    command: string[],
    timeoutSeconds = 60,
  ) =>
    request<ExecResult>(
      `/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/pods/${enc(name)}/exec`,
      { method: 'POST', body: { command, timeoutSeconds } },
    ),
  events: (cluster: string, namespace: string, limit = 30) =>
    request<{ items: K8sEvent[] }>(
      query(`/cd/clusters/${enc(cluster)}/namespaces/${enc(namespace)}/events`, { limit }),
    ),
};

export type { Container, Pod };

// ===== 发布链路（cd.v1.ReleaseService） =====

export const releaseApi = {
  pipelines: () => request<ListPipelinesResponse>('/cd/pipelines'),
  createPipeline: (body: PipelineInput) =>
    request<Pipeline>('/cd/pipelines', { method: 'POST', body }),
  // 后端 body 规则是 body:"pipeline"：请求体就是 PipelineInput 本身，code 由路径决定。
  updatePipeline: (code: string, body: PipelineInput) =>
    request<Pipeline>(`/cd/pipelines/${enc(code)}`, { method: 'PUT', body }),
  disablePipeline: (code: string) =>
    request<void>(`/cd/pipelines/${enc(code)}/disable`, { method: 'POST' }),
  environments: () => request<ListEnvironmentsResponse>('/cd/environments'),
  runs: (limit = 10) => request<ListRunsResponse>(query('/cd/runs', { limit })),
  runDetail: (id: number) => request<RunDetail>(`/cd/runs/${id}`),
  createRun: (body: CreateRunRequest) =>
    request<Run>('/cd/runs', { method: 'POST', body }),
  approve: (id: number, comment = '') =>
    request<void>(`/cd/runs/${id}/approve`, { method: 'POST', body: { comment } }),
  reject: (id: number, comment = '') =>
    request<void>(`/cd/runs/${id}/reject`, { method: 'POST', body: { comment } }),
  // retry 只对 failed 的运行开放：从失败阶段续跑，已完成阶段不重做。
  retry: (id: number) => request<Run>(`/cd/runs/${id}/retry`, { method: 'POST' }),
  // retryNotify 重发本次运行的通知（按运行上记的消息中心记录 id 触发重投）。
  retryNotify: (id: number) => request<Notification>(`/cd/runs/${id}/notify/retry`, { method: 'POST' }),
  rollback: (environment: string, comment = '') =>
    request<Run>(`/cd/environments/${enc(environment)}/rollback`, {
      method: 'POST',
      body: { comment },
    }),
  webhookEvents: (limit = 20) =>
    request<ListWebhookEventsResponse>(query('/cd/webhook-events', { limit })),
  overview: () => request<ReleaseOverview>('/cd/release-overview'),
  gitRepos: (keyword = '', limit = 200) =>
    request<ListGitReposResponse>(query('/cd/git/repos', { query: keyword, limit })),
  gitBranches: (repository: string, keyword = '', limit = 200) =>
    request<ListGitBranchesResponse>(
      query('/cd/git/branches', { repository, query: keyword, limit }),
    ),
};