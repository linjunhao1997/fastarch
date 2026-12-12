/**
 * 工作负载管控面：按「集群 → 命名空间 → 工作负载 → Pod」四层操作。
 * 覆盖 deployment/statefulset/daemonset 的查看、创建、扩缩容、滚动重启、删除，
 * 以及 Pod 的日志跟随、一次性 exec、删除与命名空间最近事件。
 */
import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Drawer,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { clusterApi } from '@/cd/api/cd';
import type { K8sEvent, Pod, Workload } from '@/cd/types/cd';
import StreamLogDrawer from '@/cd/components/StreamLogDrawer';
import ExecModal from '@/cd/components/ExecModal';
import WorkloadManifestDrawer from '@/cd/components/WorkloadManifestDrawer';
import { PERMISSIONS } from '@/shared/types/permissions';
import { usePermissions } from '@/shared/hooks/permission-context';

const { Text } = Typography;

const KIND_LABEL: Record<string, string> = {
  deployment: 'Deployment',
  statefulset: 'StatefulSet',
  daemonset: 'DaemonSet',
};

const KIND_COLOR: Record<string, string> = {
  deployment: 'blue',
  statefulset: 'purple',
  daemonset: 'cyan',
};

const PHASE_COLOR: Record<string, string> = {
  Running: 'green',
  Pending: 'orange',
  Succeeded: 'blue',
  Failed: 'red',
  Unknown: 'default',
};

const parsePairs = (raw: string): Record<string, string> => {
  const out: Record<string, string> = {};
  raw
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
    .forEach((line) => {
      const idx = line.indexOf('=');
      if (idx <= 0) return;
      out[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
    });
  return out;
};

interface CreateFormValues {
  name: string;
  image: string;
  replicas: number;
  containerPort?: number;
  labelsText?: string;
  envText?: string;
}

export default function WorkloadsPage() {
  const qc = useQueryClient();
  const { message } = App.useApp();
  const { hasPermission } = usePermissions();
  const [cluster, setCluster] = useState('');
  const [namespace, setNamespace] = useState('');
  const [kind, setKind] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [scaling, setScaling] = useState<Workload | null>(null);
  const [scaleValue, setScaleValue] = useState(1);
  const [podTarget, setPodTarget] = useState<Workload | null>(null);
  const [manifestTarget, setManifestTarget] = useState<Workload | null>(null);
  const [logsPod, setLogsPod] = useState<Pod | null>(null);
  const [execPod, setExecPod] = useState<Pod | null>(null);
  const [form] = Form.useForm<CreateFormValues>();

  const clustersQuery = useQuery({
    queryKey: ['cd', 'clusters'],
    queryFn: () => clusterApi.list(),
    refetchInterval: 30000,
  });
  const clusters = clustersQuery.data?.items ?? [];
  const currentCluster = cluster || clusters.find((c) => c.isDefault)?.name || clusters[0]?.name || '';

  const namespacesQuery = useQuery({
    queryKey: ['cd', 'namespaces', currentCluster],
    queryFn: () => clusterApi.namespaces(currentCluster),
    enabled: Boolean(currentCluster),
  });
  const namespaces = (namespacesQuery.data?.items ?? []).map((n) => n.name);

  // 命名空间第一次加载后挑一个真正有负载的：平台服务在 fastarch-platform，
  // 流水线应用在 fastarch-<env>，比默认落到空的 default 更有用。
  const namespacePicked = useRef(false);
  useEffect(() => {
    if (namespacePicked.current || namespaces.length === 0) return;
    const preferred = ['fastarch-platform', 'fastarch-dev', 'default'].find((n) => namespaces.includes(n));
    setNamespace(preferred ?? namespaces[0]);
    namespacePicked.current = true;
  }, [namespaces]);


  const workloadsQuery = useQuery({
    queryKey: ['cd', 'workloads', currentCluster, namespace, kind],
    queryFn: () => clusterApi.workloads({ cluster: currentCluster, namespace, kind }),
    enabled: Boolean(currentCluster && namespace),
    refetchInterval: 20000,
  });

  const eventsQuery = useQuery({
    queryKey: ['cd', 'events', currentCluster, namespace],
    queryFn: () => clusterApi.events(currentCluster, namespace, 30),
    enabled: Boolean(currentCluster && namespace) && hasPermission(PERMISSIONS.cdEventList),
    refetchInterval: 30000,
  });

  const refreshAll = async () => {
    await Promise.all([
      qc.invalidateQueries({ queryKey: ['cd', 'workloads'] }),
      qc.invalidateQueries({ queryKey: ['cd', 'pods'] }),
      qc.invalidateQueries({ queryKey: ['cd', 'events'] }),
    ]);
  };

  const createMutation = useMutation({
    mutationFn: async (values: CreateFormValues) =>
      clusterApi.createWorkload(currentCluster, namespace, {
        name: values.name.trim(),
        image: values.image.trim(),
        replicas: values.replicas ?? 1,
        containerPort: values.containerPort ?? 0,
        labels: parsePairs(values.labelsText ?? ''),
        env: parsePairs(values.envText ?? ''),
      }),
    onSuccess: async (w) => {
      message.success(`已创建 ${KIND_LABEL[w.kind] ?? w.kind} / ${w.name}`);
      setCreateOpen(false);
      form.resetFields();
      await refreshAll();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const scaleMutation = useMutation({
    mutationFn: async () => {
      if (!scaling) throw new Error('未选择工作负载');
      return clusterApi.scaleWorkload(currentCluster, namespace, scaling.name, scaleValue, scaling.kind);
    },
    onSuccess: async () => {
      message.success('副本数已更新');
      setScaling(null);
      await refreshAll();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const restartMutation = useMutation({
    mutationFn: async (w: Workload) =>
      clusterApi.restartWorkload(currentCluster, namespace, w.name, w.kind),
    onSuccess: async () => {
      message.success('已触发滚动重启');
      await refreshAll();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const deleteMutation = useMutation({
    mutationFn: async (w: Workload) => clusterApi.deleteWorkload(currentCluster, namespace, w.name, w.kind),
    onSuccess: async () => {
      message.success('工作负载已删除');
      await refreshAll();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const columns: TableColumnsType<Workload> = [
    {
      title: '类型',
      dataIndex: 'kind',
      key: 'kind',
      width: 120,
      render: (v: string) => <Tag color={KIND_COLOR[v] ?? 'default'}>{KIND_LABEL[v] ?? v}</Tag>,
    },
    { title: '名称', dataIndex: 'name', key: 'name', width: 220 },
    {
      title: '副本（期望/就绪/可用）',
      key: 'replicas',
      width: 190,
      render: (_, r) => `${r.desiredReplicas} / ${r.readyReplicas} / ${r.availableReplicas}`,
    },
    {
      title: '镜像',
      dataIndex: 'images',
      key: 'images',
      ellipsis: true,
      render: (images: string[]) => <Text style={{ fontSize: 12 }}>{(images ?? []).join('，') || '-'}</Text>,
    },
    { title: '创建', dataIndex: 'created', key: 'created', width: 170 },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 300,
      render: (_, record) => (
        <Space size={4} wrap>
          <Button size="small" type="link" onClick={() => setManifestTarget(record)}>
            清单
          </Button>
          {hasPermission(PERMISSIONS.cdPodList) ? (
            <Button size="small" type="link" onClick={() => setPodTarget(record)}>
              Pod
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdWorkloadScale) ? (
            <Button
              size="small"
              type="link"
              onClick={() => {
                setScaling(record);
                setScaleValue(record.desiredReplicas);
              }}
            >
              扩容
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdWorkloadRestart) ? (
            <Popconfirm title="滚动重启" description="将通过重启注解触发控制器重建 Pod，确认？" onConfirm={() => restartMutation.mutate(record)}>
              <Button size="small" type="link">
                重启
              </Button>
            </Popconfirm>
          ) : null}
          {hasPermission(PERMISSIONS.cdWorkloadDelete) ? (
            <Popconfirm title="删除工作负载" description="删除后其 Pod 会被回收，确认？" onConfirm={() => deleteMutation.mutate(record)}>
              <Button size="small" type="link" danger>
                删除
              </Button>
            </Popconfirm>
          ) : null}
        </Space>
      ),
    },
  ];

  const podColumns: TableColumnsType<Pod> = [
    { title: 'Pod', dataIndex: 'name', key: 'name', width: 260 },
    {
      title: '阶段',
      dataIndex: 'phase',
      key: 'phase',
      width: 110,
      render: (v: string) => <Tag color={PHASE_COLOR[v] ?? 'default'}>{v}</Tag>,
    },
    { title: '节点', dataIndex: 'node', key: 'node', width: 180 },
    { title: 'IP', dataIndex: 'ip', key: 'ip', width: 130 },
    { title: '重启', dataIndex: 'restartCount', key: 'restartCount', width: 80 },
    { title: '创建', dataIndex: 'created', key: 'created', width: 170 },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 220,
      render: (_, record) => (
        <Space size={4} wrap>
          {hasPermission(PERMISSIONS.cdPodLogs) ? (
            <Button size="small" type="link" onClick={() => setLogsPod(record)}>
              日志
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdPodExec) ? (
            <Button size="small" type="link" onClick={() => setExecPod(record)}>
              执行
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdPodDelete) ? (
            <Popconfirm
              title="删除 Pod"
              description="控制器会重建新 Pod；确认删除当前实例？"
              onConfirm={async () => {
                try {
                  await clusterApi.deletePod(currentCluster, record.namespace, record.name);
                  message.success('Pod 已删除');
                  await refreshAll();
                } catch (e) {
                  message.error((e as Error).message);
                }
              }}
            >
              <Button size="small" type="link" danger>
                删除
              </Button>
            </Popconfirm>
          ) : null}
        </Space>
      ),
    },
  ];

  const eventColumns: TableColumnsType<K8sEvent> = [
    { title: '时间', dataIndex: 'time', key: 'time', width: 170 },
    {
      title: '类型',
      dataIndex: 'type',
      key: 'type',
      width: 100,
      render: (v: string) => <Tag color={v === 'Warning' ? 'red' : 'green'}>{v}</Tag>,
    },
    { title: '原因', dataIndex: 'reason', key: 'reason', width: 170 },
    { title: '对象', dataIndex: 'object', key: 'object', width: 240 },
    { title: '次数', dataIndex: 'count', key: 'count', width: 80 },
    { title: '消息', dataIndex: 'message', key: 'message', ellipsis: true },
  ];

  const podsQuery = useQuery({
    queryKey: ['cd', 'pods', currentCluster, namespace, podTarget?.name],
    queryFn: () => clusterApi.pods(currentCluster, namespace, podTarget?.name),
    enabled: Boolean(podTarget),
    refetchInterval: 15000,
  });

  return (
    <Space direction="vertical" style={{ width: '100%' }} size={16}>
      <Card
        size="small"
        title="工作负载"
        extra={
          <Flex gap={8} align="center" wrap>
            <Select
              style={{ width: 180 }}
              placeholder="集群"
              value={currentCluster || undefined}
              onChange={(v) => setCluster(v)}
              options={clusters.map((c) => ({ value: c.name, label: `${c.name}${c.isDefault ? '（默认）' : ''}` }))}
            />
            <Select
              style={{ width: 200 }}
              placeholder="命名空间"
              value={namespace}
              onChange={setNamespace}
              showSearch
              options={namespaces.map((n) => ({ value: n, label: n }))}
            />
            <Select
              style={{ width: 160 }}
              placeholder="类型（全部）"
              value={kind || undefined}
              onChange={(v) => setKind(v ?? '')}
              allowClear
              options={Object.keys(KIND_LABEL).map((k) => ({ value: k, label: KIND_LABEL[k] }))}
            />
            {hasPermission(PERMISSIONS.cdWorkloadCreate) ? (
              <Button type="primary" onClick={() => setCreateOpen(true)} disabled={!currentCluster || !namespace}>
                创建
              </Button>
            ) : null}
            <Button onClick={refreshAll} loading={workloadsQuery.isFetching}>
              刷新
            </Button>
          </Flex>
        }
      >
        <Table
          scroll={{ x: 'max-content' }}
          rowKey={(r) => `${r.kind}/${r.namespace}/${r.name}`}
          size="small"
          columns={columns}
          dataSource={workloadsQuery.data?.items ?? []}
          loading={workloadsQuery.isLoading}
          pagination={{ pageSize: 12, showSizeChanger: false }}
          locale={{ emptyText: '该命名空间下没有匹配的工作负载' }}
        />
      </Card>

      <Card size="small" title="最近事件">
        {hasPermission(PERMISSIONS.cdEventList) ? (
          <Table
            scroll={{ x: 'max-content' }}
            rowKey={(r) => `${r.time}-${r.reason}-${r.object}-${r.message}`}
            size="small"
            columns={eventColumns}
            dataSource={eventsQuery.data?.items ?? []}
            loading={eventsQuery.isLoading}
            pagination={{ pageSize: 8, showSizeChanger: false }}
          />
        ) : (
          <Alert type="warning" showIcon message="缺少 cd.event.list 权限" />
        )}
      </Card>

      <Modal
        title={`创建 Deployment · ${namespace || '-'}`}
        open={createOpen}
        onCancel={() => setCreateOpen(false)}
        onOk={() => form.submit()}
        confirmLoading={createMutation.isPending}
        width={680}
        destroyOnClose
      >
        <Form form={form} layout="vertical" preserve={false} onFinish={(v) => createMutation.mutate(v)} initialValues={{ replicas: 1 }}>
          <Form.Item label="名称" name="name" rules={[{ required: true, message: '请输入工作负载名称' }]}>
            <Input placeholder="例如：demo-api" />
          </Form.Item>
          <Form.Item label="镜像" name="image" rules={[{ required: true, message: '请输入镜像' }]}>
            <Input placeholder="例如：nginx:1.27 或 kind 已加载的本地镜像" />
          </Form.Item>
          <Form.Item label="副本数" name="replicas" rules={[{ required: true, message: '请输入副本数' }]}>
            <InputNumber min={0} max={100} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item label="容器端口" name="containerPort">
            <InputNumber min={0} max={65535} style={{ width: '100%' }} placeholder="留空或 0 表示不声明端口" />
          </Form.Item>
          <Form.Item label="标签（每行 key=value）" name="labelsText">
            <Input.TextArea rows={2} placeholder={'app=demo\nenv=dev'} />
          </Form.Item>
          <Form.Item label="环境变量（每行 key=value）" name="envText">
            <Input.TextArea rows={2} placeholder={'LOG_LEVEL=info'} />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={`调整副本数 · ${scaling?.name ?? ''}`}
        open={Boolean(scaling)}
        onCancel={() => setScaling(null)}
        onOk={() => scaleMutation.mutate()}
        confirmLoading={scaleMutation.isPending}
        destroyOnClose
      >
        <Space direction="vertical" style={{ width: '100%' }}>
          <Text type="secondary">当前期望副本：{scaling?.desiredReplicas ?? '-'}</Text>
          <InputNumber min={0} max={100} value={scaleValue} onChange={(v) => setScaleValue(v ?? 0)} style={{ width: '100%' }} />
        </Space>
      </Modal>

      <Drawer
        title={`Pod · ${podTarget?.name ?? ''}`}
        open={Boolean(podTarget)}
        onClose={() => setPodTarget(null)}
        width={1040}
        destroyOnClose
      >
        <Space direction="vertical" style={{ width: '100%' }} size={16}>
          <Descriptions size="small" column={2}>
            <Descriptions.Item label="工作负载">{podTarget?.name}</Descriptions.Item>
            <Descriptions.Item label="类型">{KIND_LABEL[podTarget?.kind ?? ''] ?? podTarget?.kind}</Descriptions.Item>
            <Descriptions.Item label="命名空间">{podTarget?.namespace}</Descriptions.Item>
            <Descriptions.Item label="集群">{podTarget?.cluster}</Descriptions.Item>
          </Descriptions>
          <Table
            scroll={{ x: 'max-content' }}
            rowKey="name"
            size="small"
            columns={podColumns}
            dataSource={podsQuery.data?.items ?? []}
            loading={podsQuery.isLoading}
            pagination={{ pageSize: 8, showSizeChanger: false }}
          />
        </Space>
      </Drawer>

      <WorkloadManifestDrawer
        open={Boolean(manifestTarget)}
        cluster={manifestTarget?.cluster || currentCluster}
        target={manifestTarget}
        onClose={() => setManifestTarget(null)}
      />

      <StreamLogDrawer
        title={`Pod 日志 · ${logsPod?.name ?? ''}`}
        open={Boolean(logsPod)}
        onClose={() => setLogsPod(null)}
        hint="默认读取最后 200 行并跟随；多容器 Pod 取第一个容器。"
        start={(onLine) => {
          const pod = logsPod;
          if (!pod) return { abort: () => {}, done: Promise.resolve() };
          return clusterApi.podLogs(
            pod.cluster || currentCluster,
            pod.namespace || namespace,
            pod.name,
            { tail: 200, follow: true },
            (l) => onLine(l.line),
          );
        }}
      />

      <ExecModal
        open={Boolean(execPod)}
        title={`Pod 内执行 · ${execPod?.name ?? ''}`}
        onClose={() => setExecPod(null)}
        run={(command) =>
          clusterApi.execPod(
            execPod?.cluster || currentCluster,
            execPod?.namespace || namespace,
            execPod?.name ?? '',
            command,
            60,
          )
        }
      />
    </Space>
  );
}
