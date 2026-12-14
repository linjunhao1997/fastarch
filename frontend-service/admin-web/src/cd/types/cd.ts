/**
 * cd 控制台类型（cd.v1，与 idl/proto/cd/*.proto 字段一一对应）。
 * 字段名用 protojson 的 camelCase；查询参数用 snake_case（网关 query 映射）。
 */

export interface PortMapping {
  hostPort: number;
  containerPort: number;
  protocol: string;
  hostIp: string;
}

export interface Container {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  created: string;
  ports: PortMapping[];
  command: string;
  labels: Record<string, string>;
}

export interface ListContainersResponse {
  items: Container[];
  total: number;
}

export interface EnvVar {
  key: string;
  value: string;
}

export interface Mount {
  type: string;
  source: string;
  destination: string;
  readOnly: boolean;
}

export interface ResourceUsage {
  cpuPercent: number;
  memoryUsage: number;
  memoryLimit: number;
  networkRx: number;
  networkTx: number;
  blockRead: number;
  blockWrite: number;
}

export interface ContainerDetail {
  summary?: Container;
  env: EnvVar[];
  mounts: Mount[];
  usage?: ResourceUsage;
  restartPolicy: string;
  startedAt: string;
  finishedAt: string;
}

export interface LogLine {
  stream: string;
  line: string;
}

export interface ExecResult {
  stdout: string;
  stderr: string;
  exitCode: number;
}

export interface Image {
  id: string;
  repoTags: string[];
  repoDigests: string[];
  /** 字节数（int64 以字符串下发） */
  size: string;
  created: string;
  labels: Record<string, string>;
}

export interface ListImagesResponse {
  items: Image[];
  total: number;
}

export interface BuildLine {
  line: string;
}

export interface BuildImageRequest {
  contextDir: string;
  image: string;
  version?: string;
  dockerfile?: string;
  buildArgs?: Record<string, string>;
}

export interface Cluster {
  name: string;
  server: string;
  version: string;
  status: string;
  isDefault: boolean;
}

export interface ListClustersResponse {
  items: Cluster[];
}

export interface ClusterSummary {
  cluster: string;
  nodes: number;
  namespaces: number;
  workloads: number;
  pods: number;
  podsRunning: number;
  version: string;
  server: string;
}

export interface Namespace {
  name: string;
  status: string;
  created: string;
}

export interface Node {
  name: string;
  status: string;
  roles: string[];
  version: string;
  internalIp: string;
  osImage: string;
  containerRuntime: string;
  created: string;
  schedulable: boolean;
}

export interface Workload {
  cluster: string;
  namespace: string;
  kind: string;
  name: string;
  /** 原型为 int32，JSON 直出数字 */
  desiredReplicas: number;
  readyReplicas: number;
  availableReplicas: number;
  images: string[];
  created: string;
  labels: Record<string, string>;
}

export interface ListWorkloadsResponse {
  items: Workload[];
  total: number;
}

/** 工作负载期望状态：端口、副本数、探针、域名这些通用配置存在 cd 里。 */
export interface WorkloadSpec {
  cluster: string;
  namespace: string;
  name: string;
  kind: string;
  appCode: string;
  image: string;
  replicas: number;
  containerPort: number;
  servicePort: number;
  healthPath: string;
  ingressHost: string;
  imagePullSecret: string;
  envJson: string;
  resourcesJson: string;
  labelsJson: string;
  /** platform（只登记） / pipeline（cd 发布） */
  source: string;
  /** false 表示还没登记过期望状态 */
  found: boolean;
  updateTime: string;
}

export interface UpdateWorkloadSpecRequest {
  kind?: string;
  image: string;
  replicas: number;
  containerPort: number;
  servicePort: number;
  healthPath?: string;
  ingressHost?: string;
  imagePullSecret?: string;
  envJson?: string;
  resourcesJson?: string;
  labelsJson?: string;
}

/** 工作负载清单对照：期望（cd 渲染）与实际（集群对象）。 */
export interface WorkloadManifest {
  desiredYaml: string;
  actualYaml: string;
  specFound: boolean;
  desiredReplicas: number;
  containerPort: number;
  image: string;
  /** platform（只登记） / pipeline（cd 发布） */
  source: string;
}

export interface Pod {
  cluster: string;
  namespace: string;
  name: string;
  phase: string;
  node: string;
  ip: string;
  restartCount: number;
  images: string[];
  created: string;
  statusReason: string;
}

export interface ListPodsResponse {
  items: Pod[];
  total: number;
}

export interface K8sEvent {
  time: string;
  type: string;
  reason: string;
  object: string;
  message: string;
  /** int64 以字符串下发 */
  count: string;
  namespace: string;
}

export interface CreateWorkloadRequest {
  name: string;
  image: string;
  replicas: number;
  containerPort?: number;
  labels?: Record<string, string>;
  env?: Record<string, string>;
}

export interface ListWorkloadsParams {
  cluster: string;
  namespace: string;
  kind?: string;
}

// ===== 发布链路（原 8084 发布控制台，现 cd.v1.ReleaseService） =====

export interface Pipeline {
  id: number;
  code: string;
  name: string;
  image: string;
  buildContext: string;
  containerPort: number;
  healthPath: string;
  description: string;
  enabled: boolean;
  repoUrl: string;
  branchFilter: string;
  versionStrategy: string;
  webhookEnvironment: string;
  webhookConfigured: boolean;
  notifyOnSuccess: boolean;
  /** 服务清单路径（相对仓库根）；layout=monorepo 时必填，由 cd 自动发现服务与受影响集合 */
  manifest: string;
  /** 仓库形态，取值来自字典 repo_layout；空值由后端按 manifest 推断 */
  layout: string;
  createTime: string;
}

/** 字典类型（cd.v1 DictType） */
export interface DictType {
  id: string;
  code: string;
  name: string;
  status: string;
}

/** 字典项（cd.v1 DictItem） */
export interface DictItem {
  id: string;
  typeId: string;
  label: string;
  value: string;
  sort: number;
  status: string;
}

export interface Environment {
  code: string;
  name: string;
  runtime: string;
  url: string;
  port: number;
  requiresApproval: boolean;
  currentVersion: string;
  previousVersion: string;
  status: string;
}

export interface Run {
  id: number;
  pipeline: string;
  environment: string;
  /** release / rollback */
  kind: string;
  version: string;
  image: string;
  status: string;
  stage: string;
  error: string;
  operator: string;
  sourceRef: string;
  commitSha: string;
  startedAt: string;
  finishedAt: string;
  createTime: string;
  /** 本次运行的通知投递结果（没配通知或老记录时为空） */
  notification?: Notification;
}

/** 通知投递结果：pending / sent / failed / skipped */
export interface Notification {
  status: string;
  /** 消息中心渠道 code */
  channel: string;
  /** 消息中心发送记录 id，重发按它触发 */
  recordId: number;
  error: string;
  time: string;
  /** 消息中心已自动重试次数 */
  retryCount: number;
}

export interface Approval {
  status: string;
  comment: string;
  approver: string;
  decidedAt: string;
}

export interface RunDetail {
  run: Run;
  pipeline: Pipeline;
  environment: Environment;
  approval?: Approval;
  approvalPending: boolean;
  log: string;
  stages: RunStage[];
  /** 本次运行的产物台账：commit / image / deployment / endpoint */
  artifacts: Artifact[];
}

/** 运行产物：源码提交、镜像（含 digest）、部署目标、入口地址。 */
export interface Artifact {
  stage: string;
  kind: string;
  name: string;
  ref: string;
  digest: string;
  sizeBytes: number;
  metaJson: string;
  createTime: string;
}

export interface RunStage {
  id: number;
  /** checkout / build / push / approval / deploy / verify / rollback */
  name: string;
  status: string;
  log: string;
  error: string;
  startedAt: string;
  finishedAt: string;
  /** 阶段顺序，从 1 开始 */
  seq: number;
  /** 结构化产出（JSON 字符串） */
  outputsJson: string;
}

export interface PipelineInput {
  code: string;
  name: string;
  image: string;
  buildContext: string;
  containerPort: number;
  healthPath: string;
  description: string;
  enabled: boolean;
  repoUrl: string;
  branchFilter: string;
  versionStrategy: string;
  webhookEnvironment: string;
  /** 成功发布也推送通知（默认关闭） */
  notifyOnSuccess: boolean;
  /** 服务清单路径；仅 layout=monorepo 时填（cd 自动推导版本与受影响服务） */
  manifest: string;
  /** 仓库形态，取值来自字典 repo_layout：monorepo 单仓多服务 / polyrepo 单仓单服务 */
  layout: string;
  /** 更新时留空表示保留原密钥 */
  webhookSecret: string;
}

export interface WebhookEvent {
  id: number;
  pipeline: string;
  provider: string;
  event: string;
  repo: string;
  ref: string;
  branch: string;
  tag: string;
  commitSha: string;
  version: string;
  runId: number;
  status: string;
  message: string;
  createTime: string;
}

export interface ReleaseOverview {
  pipelines: number;
  environments: number;
  pendingApprovals: number;
  runs: number;
}

export interface ListPipelinesResponse {
  items: Pipeline[];
}

// ===== Git 仓库/分支选择 =====

export interface GitRepo {
  fullName: string;
  name: string;
  cloneUrl: string;
  webUrl: string;
  defaultBranch: string;
  private: boolean;
  description: string;
}

export interface ListGitReposResponse {
  items: GitRepo[];
  provider: string;
  configured: boolean;
  hasMore: boolean;
  message: string;
}

export interface GitBranch {
  name: string;
  commitSha: string;
  protected: boolean;
  isDefault: boolean;
}

export interface ListGitBranchesResponse {
  items: GitBranch[];
  defaultBranch: string;
  provider: string;
  message: string;
}

export interface ListEnvironmentsResponse {
  items: Environment[];
}

export interface ListRunsResponse {
  items: Run[];
}

export interface ListWebhookEventsResponse {
  items: WebhookEvent[];
}

export interface CreateRunRequest {
  pipeline: string;
  environment: string;
  version: string;
}