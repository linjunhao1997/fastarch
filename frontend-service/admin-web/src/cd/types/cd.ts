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
