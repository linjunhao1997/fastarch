/**
 * 发布记录：运行列表、发起发布、审批/拒绝、运行详情与 Git Webhook 审计。
 * 全部走 cd.v1.ReleaseService；旧 8084 控制台的登录/会话/CSRF 不再参与。
 */
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert, Button, Card, Descriptions, Drawer, Form, Input, Modal, Popconfirm, Select, Space, Steps, Table, Tag, Typography,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { releaseApi } from '@/cd/api/cd';
import type { Run, WebhookEvent } from '@/cd/types/cd';
import { usePermissions } from '@/shared/hooks/permission-context';
import { PERMISSIONS } from '@/shared/types/permissions';

const { Text, Paragraph } = Typography;
const { TextArea } = Input;

const runColor = (status: string) => {
  switch (status) {
    case 'succeeded': return 'green';
    case 'failed': return 'red';
    case 'rejected': return 'volcano';
    case 'awaiting_approval': return 'orange';
    case 'running': return 'processing';
    default: return 'default';
  }
};

const webhookColor = (status: string) => {
  switch (status) {
    case 'accepted': return 'green';
    case 'rejected': return 'red';
    case 'conflict': return 'orange';
    case 'ignored': return 'default';
    default: return 'blue';
  }
};

const stageLabel: Record<string, string> = {
  detect: '变更检测',
  checkout: '获取源码',
  build: '构建镜像',
  push: '推送镜像',
  approval: '审批',
  deploy: '部署',
  verify: '健康检查',
  rollback: '回滚部署',
};

/** monorepo 模式下阶段名带服务后缀（build:iam），这里拆开显示成「构建镜像 · iam」。 */
const stageName = (stage: string): string => {
  const key = stage.split(':')[0];
  const label = stageLabel[key];
  if (!label) return stage;
  const sub = stage.includes(':') ? stage.slice(stage.indexOf(':') + 1) : '';
  return sub ? `${label} · ${sub}` : label;
};

const artifactLabel: Record<string, string> = {
  commit: '源码提交',
  image: '镜像',
  deployment: '部署目标',
  endpoint: '入口地址',
};

const artifactColor: Record<string, string> = {
  commit: 'blue',
  image: 'green',
  deployment: 'purple',
  endpoint: 'cyan',
};

/** 阶段产出摘要：把 outputs_json 压成一行 key=value，不想让人点开日志才看得见证据。 */
const outputsSummary = (raw?: string): string => {
  if (!raw) return '';
  try {
    const obj = JSON.parse(raw) as Record<string, unknown>;
    const priority = ['commit', 'ref', 'image', 'digest', 'namespace', 'workload', 'url', 'skipped', 'reason', 'ok'];
    const keys = [
      ...priority.filter((k) => k in obj),
      ...Object.keys(obj).filter((k) => !priority.includes(k)),
    ];
    return keys
      .filter((k) => obj[k] !== '' && obj[k] !== 0 && obj[k] !== false)
      .map((k) => `${k}=${String(obj[k])}`)
      .join(' · ');
  } catch {
    return '';
  }
};

const formatBytes = (raw: number | string) => {
  const n = Number(raw);
  if (!n) return '-';
  const units = ['B', 'KB', 'MB', 'GB'];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i += 1;
  }
  return `${v.toFixed(v >= 10 || i === 0 ? 0 : 1)} ${units[i]}`;
};

const stageStepStatus = (status: string) => {
  switch (status) {
    case 'succeeded': return 'finish' as const;
    case 'failed': return 'error' as const;
    case 'running': return 'process' as const;
    default: return 'wait' as const;
  }
};

export default function ReleasesPage() {
  const { hasPermission } = usePermissions();
  const queryClient = useQueryClient();
  const [notice, setNotice] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [detailId, setDetailId] = useState<number | null>(null);
  const [stageId, setStageId] = useState<number | null>(null);
  const [rejectId, setRejectId] = useState<number | null>(null);
  const [rejectComment, setRejectComment] = useState('');
  const [form] = Form.useForm<{ pipeline: string; environment: string; version: string }>();

  const runsQuery = useQuery({
    queryKey: ['cd', 'runs'],
    queryFn: () => releaseApi.runs(20),
    enabled: hasPermission(PERMISSIONS.cdReleaseList),
    refetchInterval: 15000,
  });

  const pipelinesQuery = useQuery({
    queryKey: ['cd', 'pipelines'],
    queryFn: () => releaseApi.pipelines(),
    enabled: hasPermission(PERMISSIONS.cdReleaseList),
  });

  const envsQuery = useQuery({
    queryKey: ['cd', 'environments'],
    queryFn: () => releaseApi.environments(),
    enabled: hasPermission(PERMISSIONS.cdReleaseList),
  });

  const detailQuery = useQuery({
    queryKey: ['cd', 'run', detailId],
    queryFn: () => releaseApi.runDetail(detailId as number),
    enabled: detailId !== null && hasPermission(PERMISSIONS.cdReleaseGet),
    refetchInterval: 5000,
  });

  const webhooksQuery = useQuery({
    queryKey: ['cd', 'webhook-events'],
    queryFn: () => releaseApi.webhookEvents(20),
    enabled: hasPermission(PERMISSIONS.cdWebhookList),
    refetchInterval: 30000,
  });

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['cd', 'runs'] });
    void queryClient.invalidateQueries({ queryKey: ['cd', 'release-overview'] });
  };

  const createRun = useMutation({
    mutationFn: (v: { pipeline: string; environment: string; version: string }) =>
      releaseApi.createRun(v),
    onSuccess: (run) => {
      setCreateOpen(false);
      form.resetFields();
      setNotice(`已提交发布：运行 #${run.id}（${run.pipeline} → ${run.environment} ${run.version}）`);
      refresh();
    },
    onError: (e: Error) => setNotice(e.message),
  });

  const approve = useMutation({
    mutationFn: (id: number) => releaseApi.approve(id),
    onSuccess: (_, id) => {
      setNotice(`已通过运行 #${id}`);
      refresh();
      void queryClient.invalidateQueries({ queryKey: ['cd', 'run', id] });
    },
    onError: (e: Error) => setNotice(e.message),
  });

  const reject = useMutation({
    mutationFn: (v: { id: number; comment: string }) => releaseApi.reject(v.id, v.comment),
    onSuccess: (_, v) => {
      setRejectId(null);
      setRejectComment('');
      setNotice(`已拒绝运行 #${v.id}`);
      refresh();
      void queryClient.invalidateQueries({ queryKey: ['cd', 'run', v.id] });
    },
    onError: (e: Error) => setNotice(e.message),
  });

  // 重试是在同一条运行上从失败阶段续跑，不新建记录，所以提示里点明起始阶段。
  const retry = useMutation({
    mutationFn: (id: number) => releaseApi.retry(id),
    onSuccess: (run) => {
      const from = run.stage && run.stage !== 'done' ? `「${stageName(run.stage)}」阶段` : '失败阶段';
      setNotice(`运行 #${run.id} 已从${from}重新开始`);
      refresh();
      void queryClient.invalidateQueries({ queryKey: ['cd', 'run', run.id] });
    },
    onError: (e: Error) => setNotice(e.message),
  });

  // 通知重发只对失败/卡住的通知有意义：复用消息中心那条发送记录，不新建留痕。
  const retryNotify = useMutation({
    mutationFn: (id: number) => releaseApi.retryNotify(id),
    onSuccess: (n, id) => {
      setNotice(`运行 #${id} 的通知已重新排队（${n.status || 'pending'}）`);
      void queryClient.invalidateQueries({ queryKey: ['cd', 'run', id] });
    },
    onError: (e: Error) => setNotice(e.message),
  });

  const columns: TableColumnsType<Run> = [
    { title: '运行', dataIndex: 'id', key: 'id', width: 80, render: (v: number) => `#${v}` },
    { title: '流水线', dataIndex: 'pipeline', key: 'pipeline', width: 130 },
    { title: '环境', dataIndex: 'environment', key: 'environment', width: 90 },
    { title: '类型', dataIndex: 'kind', key: 'kind', width: 90, render: (v: string) => (
      <Tag color={v === 'rollback' ? 'purple' : 'blue'}>{v === 'rollback' ? '回滚' : '发布'}</Tag>
    ) },
    { title: '版本', dataIndex: 'version', key: 'version', width: 140 },
    { title: '状态', dataIndex: 'status', key: 'status', width: 140, render: (v: string, r) => (
      <Space direction="vertical" size={0}>
        <Tag color={runColor(v)}>{v}</Tag>
        <Text type="secondary">{r.stage}</Text>
      </Space>
    ) },
    { title: '操作人', dataIndex: 'operator', key: 'operator', width: 160, ellipsis: true },
    { title: '开始', dataIndex: 'startedAt', key: 'started', width: 170, render: (v: string) => v || '-' },
    { title: '完成', dataIndex: 'finishedAt', key: 'finished', width: 170, render: (v: string) => v || '-' },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 200,
      render: (_, r) => (
        <Space size={4} wrap>
          {hasPermission(PERMISSIONS.cdReleaseGet) ? (
            <Button size="small" onClick={() => setDetailId(r.id)}>详情</Button>
          ) : null}
          {r.status === 'awaiting_approval' && hasPermission(PERMISSIONS.cdReleaseApprove) ? (
            <Button size="small" type="primary" loading={approve.isPending} onClick={() => approve.mutate(r.id)}>
              通过
            </Button>
          ) : null}
          {r.status === 'awaiting_approval' && hasPermission(PERMISSIONS.cdReleaseReject) ? (
            <Button size="small" danger onClick={() => setRejectId(r.id)}>拒绝</Button>
          ) : null}
          {r.status === 'failed' && hasPermission(PERMISSIONS.cdReleaseCreate) ? (
            <Popconfirm
              title="从失败处重试"
              description="重跑失败阶段及后续，已完成阶段不会重复执行"
              okText="重试"
              cancelText="取消"
              onConfirm={() => retry.mutate(r.id)}
            >
              <Button size="small" loading={retry.isPending}>重试</Button>
            </Popconfirm>
          ) : null}
        </Space>
      ),
    },
  ];

  const webhookColumns: TableColumnsType<WebhookEvent> = [
    { title: '时间', dataIndex: 'createTime', key: 'time', width: 170 },
    { title: '流水线', dataIndex: 'pipeline', key: 'pipeline', width: 120 },
    { title: '来源', dataIndex: 'provider', key: 'provider', width: 100 },
    { title: '事件', dataIndex: 'event', key: 'event', width: 110 },
    { title: '分支 / 标签', key: 'ref', width: 150, render: (_, r) => r.tag || r.branch || '-' },
    { title: '版本', dataIndex: 'version', key: 'version', width: 130, render: (v: string) => v || '-' },
    { title: '状态', dataIndex: 'status', key: 'status', width: 110, render: (v: string) => (
      <Tag color={webhookColor(v)}>{v}</Tag>
    ) },
    { title: '说明', dataIndex: 'message', key: 'message', ellipsis: true },
  ];

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {notice ? <Alert type="info" showIcon message={notice} closable onClose={() => setNotice('')} /> : null}

      <Card
        title="运行记录"
        extra={hasPermission(PERMISSIONS.cdReleaseCreate) ? (
          <Button type="primary" onClick={() => setCreateOpen(true)}>发起发布</Button>
        ) : null}
      >
        <Table
          scroll={{ x: 'max-content' }}
          rowKey="id"
          size="small"
          loading={runsQuery.isLoading}
          columns={columns}
          dataSource={runsQuery.data?.items ?? []}
          pagination={false}
          locale={{ emptyText: '暂无运行记录' }}
        />
      </Card>

      <Card title="Webhook 审计">
        <Paragraph type="secondary">
          仓库侧配置 <Text code>POST /api/webhooks/git/&lt;pipeline&gt;</Text>；验签失败、分支/仓库不匹配、版本缺失都会记录在此。
        </Paragraph>
        <Table
          scroll={{ x: 'max-content' }}
          rowKey="id"
          size="small"
          loading={webhooksQuery.isLoading}
          columns={webhookColumns}
          dataSource={webhooksQuery.data?.items ?? []}
          pagination={false}
          locale={{ emptyText: '暂无 Webhook 事件' }}
        />
      </Card>

      <Modal
        title="发起发布"
        open={createOpen}
        confirmLoading={createRun.isPending}
        onCancel={() => setCreateOpen(false)}
        onOk={() => form.submit()}
        destroyOnClose
      >
        <Form
          form={form}
          layout="vertical"
          onFinish={(v) => createRun.mutate(v)}
          initialValues={{ environment: 'dev' }}
        >
          <Form.Item name="pipeline" label="流水线" rules={[{ required: true, message: '请选择流水线' }]}>
            <Select
              placeholder="选择流水线"
              options={(pipelinesQuery.data?.items ?? []).filter((p) => p.enabled).map((p) => ({
                value: p.code,
                label: `${p.code} · ${p.name}`,
              }))}
            />
          </Form.Item>
          <Form.Item name="environment" label="环境" rules={[{ required: true, message: '请选择环境' }]}>
            <Select
              placeholder="选择环境"
              options={(envsQuery.data?.items ?? []).map((e) => ({
                value: e.code,
                label: `${e.code} · ${e.name}${e.requiresApproval ? '（需审批）' : ''}`,
              }))}
            />
          </Form.Item>
          <Form.Item
            name="version"
            label="版本"
            rules={[
              { required: true, message: '请输入版本号' },
              { pattern: /^[A-Za-z0-9._-]{1,32}$/, message: '仅允许字母、数字、点、下划线和短横线，1~32 位' },
            ]}
          >
            <Input placeholder="例如 2026.12.05-1" />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title={detailId ? `运行 #${detailId}` : '运行详情'}
        width={760}
        open={detailId !== null}
        onClose={() => { setDetailId(null); setStageId(null); }}
        extra={detailQuery.data && detailQuery.data.run.status === 'failed' && hasPermission(PERMISSIONS.cdReleaseCreate) ? (
          <Popconfirm
            title="从失败处重试"
            description="重跑失败阶段及后续，已完成阶段不会重复执行"
            okText="重试"
            cancelText="取消"
            onConfirm={() => detailId !== null && retry.mutate(detailId)}
          >
            <Button type="primary" size="small" loading={retry.isPending}>从失败处重试</Button>
          </Popconfirm>
        ) : null}
      >
        {detailQuery.data ? (() => {
          const stages = detailQuery.data.stages ?? [];
          const selected = stages.find((s) => s.id === stageId);
          return (
            <Space direction="vertical" size="middle" style={{ width: '100%' }}>
              <Descriptions size="small" column={2} bordered>
                <Descriptions.Item label="流水线">{detailQuery.data.run.pipeline}</Descriptions.Item>
                <Descriptions.Item label="环境">{detailQuery.data.run.environment}</Descriptions.Item>
                <Descriptions.Item label="版本">{detailQuery.data.run.version}</Descriptions.Item>
                <Descriptions.Item label="镜像">{detailQuery.data.run.image || '-'}</Descriptions.Item>
                <Descriptions.Item label="状态">
                  <Tag color={runColor(detailQuery.data.run.status)}>{detailQuery.data.run.status}</Tag>
                  {detailQuery.data.run.stage}
                </Descriptions.Item>
                <Descriptions.Item label="类型">{detailQuery.data.run.kind}</Descriptions.Item>
                <Descriptions.Item label="操作人">{detailQuery.data.run.operator || '-'}</Descriptions.Item>
                <Descriptions.Item label="来源">
                  {detailQuery.data.run.sourceRef || '默认分支'}
                  {detailQuery.data.run.commitSha ? ` · ${detailQuery.data.run.commitSha.slice(0, 10)}` : ''}
                </Descriptions.Item>
                <Descriptions.Item label="审批">
                  {detailQuery.data.approval
                    ? `${detailQuery.data.approval.status} · ${detailQuery.data.approval.approver || '-'}`
                    : '无需审批'}
                </Descriptions.Item>
                {detailQuery.data.run.error ? (
                  <Descriptions.Item label="错误" span={2}>
                    <Text type="danger">{detailQuery.data.run.error}</Text>
                  </Descriptions.Item>
                ) : null}
              </Descriptions>

              {stages.length ? (
                <Card size="small" title="执行阶段" extra={<Text type="secondary">点击阶段查看该段日志</Text>}>
                  <Steps
                    direction="vertical"
                    size="small"
                    current={Math.max(0, stages.length - 1)}
                    items={stages.map((s) => ({
                      status: stageStepStatus(s.status),
                      title: (
                        <Button
                          type="link"
                          size="small"
                          style={{ padding: 0 }}
                          onClick={() => setStageId(s.id)}
                        >
                          {stageName(s.name)} · {s.status}
                        </Button>
                      ),
                      description: (
                        <Space direction="vertical" size={2}>
                          <Text type="secondary">
                            {s.startedAt || '—'} → {s.finishedAt || '—'}
                            {s.error ? ` · ${s.error}` : ''}
                          </Text>
                          {outputsSummary(s.outputsJson) ? (
                            <Text code style={{ fontSize: 11 }}>
                              {outputsSummary(s.outputsJson)}
                            </Text>
                          ) : null}
                        </Space>
                      ),
                    }))}
                  />
                </Card>
              ) : (
                <Alert
                  type="info"
                  showIcon
                  message="历史运行"
                  description="该记录产生于阶段表上线前，只有完整日志，没有分阶段时间线。"
                />
              )}

              <Card
                size="small"
                title="通知投递"
                extra={
                  hasPermission(PERMISSIONS.cdReleaseCreate) &&
                  detailQuery.data.run.notification &&
                  (detailQuery.data.run.notification.status === 'failed' ||
                    detailQuery.data.run.notification.status === 'pending') ? (
                    <Button
                      size="small"
                      loading={retryNotify.isPending}
                      onClick={() => retryNotify.mutate(detailQuery.data.run.id)}
                    >
                      重发通知
                    </Button>
                  ) : null
                }
              >
                {(() => {
                  const n = detailQuery.data.run.notification;
                  if (!n) {
                    return <Text type="secondary">这次运行没有发通知（未配置通知出口，或按流水线配置跳过）</Text>;
                  }
                  const meta: Record<string, { color: string; text: string }> = {
                    sent: { color: 'green', text: '已发送' },
                    failed: { color: 'red', text: '发送失败' },
                    pending: { color: 'processing', text: '待投递' },
                    skipped: { color: 'default', text: '已跳过' },
                  };
                  const view = meta[n.status] ?? { color: 'default', text: n.status };
                  return (
                    <Space direction="vertical" size={6} style={{ width: '100%' }}>
                      <Space size={16} wrap>
                        <span>
                          <Text type="secondary">状态：</Text>
                          <Tag color={view.color}>{view.text}</Tag>
                        </span>
                        <span>
                          <Text type="secondary">渠道：</Text>
                          <Text>{n.channel || '-'}</Text>
                        </span>
                        <span>
                          <Text type="secondary">结果时间：</Text>
                          <Text>{n.time || '-'}</Text>
                        </span>
                        {n.recordId ? (
                          <span>
                            <Text type="secondary">消息记录：</Text>
                            <Text>#{n.recordId}</Text>
                          </span>
                        ) : null}
                      </Space>
                      {n.retryCount ? (
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          消息中心已自动重试 {n.retryCount} 次
                        </Text>
                      ) : null}
                      {n.error ? <Text type="danger" style={{ fontSize: 12 }}>{n.error}</Text> : null}
                    </Space>
                  );
                })()}
              </Card>

              <Card size="small" title="产物" extra={<Text type="secondary">本次运行留下的可核对凭据</Text>}>
                {detailQuery.data.artifacts?.length ? (                  <Space direction="vertical" size={10} style={{ width: '100%' }}>
                    {detailQuery.data.artifacts.map((a) => (
                      <div key={`${a.kind}-${a.name}`}>
                        <Space size={8} wrap>
                          <Tag color={artifactColor[a.kind] ?? 'default'} style={{ marginInlineEnd: 0 }}>
                            {artifactLabel[a.kind] ?? a.kind}
                          </Tag>
                          <Text strong>{a.name}</Text>
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            {stageName(a.stage)}
                          </Text>
                        </Space>
                        <div style={{ marginTop: 2 }}>
                          <Text style={{ fontSize: 12 }} copyable={Boolean(a.ref)} ellipsis={{ tooltip: a.ref }}>
                            {a.ref || '-'}
                          </Text>
                          {a.digest ? (
                            <Text type="secondary" style={{ fontSize: 12, marginInlineStart: 8 }}>
                              {a.digest.replace('sha256:', '').slice(0, 12)}… · {formatBytes(a.sizeBytes)}
                            </Text>
                          ) : null}
                        </div>
                      </div>
                    ))}
                  </Space>
                ) : (
                  <Text type="secondary">这次运行没有登记产物（历史记录）</Text>
                )}
              </Card>

              {selected ? (
                <Card
                  size="small"
                  title={`${stageName(selected.name)} 日志`}
                  extra={<Button size="small" onClick={() => setStageId(null)}>返回完整日志</Button>}
                >
                  {selected.error ? <Alert type="error" showIcon message={selected.error} style={{ marginBottom: 8 }} /> : null}
                  <pre style={{ maxHeight: 360, overflow: 'auto', margin: 0, whiteSpace: 'pre-wrap' }}>
                    {selected.log || '该阶段没有输出'}
                  </pre>
                </Card>
              ) : (
                <Card size="small" title="完整执行日志">
                  <pre style={{ maxHeight: 360, overflow: 'auto', margin: 0, whiteSpace: 'pre-wrap' }}>
                    {detailQuery.data.log || '暂无日志'}
                  </pre>
                </Card>
              )}
            </Space>
          );
        })() : <Text type="secondary">加载中…</Text>}
      </Drawer>

      <Modal
        title={rejectId ? `拒绝运行 #${rejectId}` : '拒绝发布'}
        open={rejectId !== null}
        confirmLoading={reject.isPending}
        onCancel={() => { setRejectId(null); setRejectComment(''); }}
        onOk={() => rejectId && reject.mutate({ id: rejectId, comment: rejectComment })}
      >
        <TextArea
          rows={3}
          value={rejectComment}
          onChange={(e) => setRejectComment(e.target.value)}
          placeholder="拒绝原因（可选）"
        />
      </Modal>
    </Space>
  );
}
