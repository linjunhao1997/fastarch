/**
 * 发布流水线：流水线清单与环境指针，支持把环境回滚到上一版本。
 * 原 8084 发布控制台的「流水线/环境/回滚」能力，现走 cd.v1.ReleaseService。
 */
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Card, Col, Popconfirm, Row, Space, Statistic, Table, Tag, Typography } from 'antd';
import type { TableColumnsType } from 'antd';
import { releaseApi } from '@/cd/api/cd';
import type { Environment, Pipeline } from '@/cd/types/cd';
import PipelineFormDrawer from '@/cd/components/PipelineFormDrawer';
import { usePermissions } from '@/shared/hooks/permission-context';
import { PERMISSIONS } from '@/shared/types/permissions';

// 仓库形态的中文名与字典 repo_layout 一致；layout 为空的老数据按服务清单兜底。
const layoutOf = (p: Pipeline) => p.layout || (p.manifest ? 'monorepo' : 'polyrepo');
const layoutLabel = (layout: string) => (layout === 'monorepo' ? '单仓多服务' : '单仓单服务');

const { Text, Paragraph } = Typography;

const envColor = (status: string) => {
  if (status === 'ready') return 'green';
  if (status === 'deploying') return 'processing';
  if (status === 'degraded') return 'orange';
  if (status === 'failed') return 'red';
  return 'default';
};

export default function PipelinesPage() {
  const { hasPermission } = usePermissions();
  const queryClient = useQueryClient();
  const [notice, setNotice] = useState('');
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Pipeline | null>(null);

  const overviewQuery = useQuery({
    queryKey: ['cd', 'release-overview'],
    queryFn: () => releaseApi.overview(),
    enabled: hasPermission(PERMISSIONS.cdReleaseList),
    refetchInterval: 30000,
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
    refetchInterval: 30000,
  });

  const rollback = useMutation({
    mutationFn: (code: string) => releaseApi.rollback(code),
    onSuccess: (run, code) => {
      setNotice(`已提交回滚：环境 ${code}，运行 #${run.id}`);
      void queryClient.invalidateQueries({ queryKey: ['cd', 'environments'] });
      void queryClient.invalidateQueries({ queryKey: ['cd', 'release-overview'] });
    },
    onError: (e: Error) => setNotice(e.message),
  });

  const disablePipeline = useMutation({
    mutationFn: (code: string) => releaseApi.disablePipeline(code),
    onSuccess: (_, code) => {
      setNotice(`流水线 ${code} 已停用`);
      void queryClient.invalidateQueries({ queryKey: ['cd', 'pipelines'] });
      void queryClient.invalidateQueries({ queryKey: ['cd', 'release-overview'] });
    },
    onError: (e: Error) => setNotice(e.message),
  });

  const pipelineColumns: TableColumnsType<Pipeline> = [
    { title: '流水线', dataIndex: 'code', key: 'code', width: 160, render: (v: string, r) => (
      <Space direction="vertical" size={0}>
        <Text strong>{v}</Text>
        <Text type="secondary">{r.name}</Text>
      </Space>
    ) },
    { title: '镜像', dataIndex: 'image', key: 'image', ellipsis: true },
    {
      title: '仓库形态',
      key: 'layout',
      width: 150,
      render: (_, r) => (
        <Space direction="vertical" size={0}>
          <Tag color={layoutOf(r) === 'monorepo' ? 'blue' : 'default'}>{layoutLabel(layoutOf(r))}</Tag>
          {r.manifest ? <Text type="secondary">{r.manifest}</Text> : null}
        </Space>
      ),
    },
    { title: '端口', dataIndex: 'containerPort', key: 'port', width: 80 },
    { title: '健康检查', dataIndex: 'healthPath', key: 'health', width: 130, render: (v: string) => v || '-' },
    { title: '仓库 / 分支', key: 'repo', ellipsis: true, render: (_, r) => (
      <Space direction="vertical" size={0}>
        <Text>{r.repoUrl || '未配置仓库'}</Text>
        <Text type="secondary">{r.branchFilter || '任意分支'}</Text>
      </Space>
    ) },
    { title: 'Webhook', key: 'webhook', width: 150, render: (_, r) => (
      <Space direction="vertical" size={0}>
        <Tag color={r.webhookConfigured ? 'green' : 'default'}>{r.webhookConfigured ? '已配置' : '未配置'}</Tag>
        <Text type="secondary">{r.webhookEnvironment || 'dev'}</Text>
      </Space>
    ) },
    { title: '通知', key: 'notify', width: 110, render: (_, r) => (
      <Tag color={r.notifyOnSuccess ? 'blue' : 'default'}>
        {r.notifyOnSuccess ? '成功+失败' : '仅失败'}
      </Tag>
    ) },
    { title: '状态', dataIndex: 'enabled', key: 'enabled', width: 90, render: (v: boolean) => (
      <Tag color={v ? 'green' : 'default'}>{v ? '启用' : '停用'}</Tag>
    ) },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 150,
      render: (_, r) => hasPermission(PERMISSIONS.cdPipelineManage) ? (
        <Space size="small">
          <Button size="small" onClick={() => { setEditing(r); setFormOpen(true); }}>
            编辑
          </Button>
          <Popconfirm
            title={`停用 ${r.code}？`}
            description="历史运行记录会保留；停用后不能再发起新运行。"
            okText="停用"
            disabled={!r.enabled}
            onConfirm={() => disablePipeline.mutate(r.code)}
          >
            <Button size="small" danger disabled={!r.enabled} loading={disablePipeline.isPending}>
              停用
            </Button>
          </Popconfirm>
        </Space>
      ) : <Text type="secondary">-</Text>,
    },
  ];

  const envColumns: TableColumnsType<Environment> = [
    { title: '环境', dataIndex: 'code', key: 'code', width: 130, render: (v: string, r) => (
      <Space direction="vertical" size={0}>
        <Text strong>{v}</Text>
        <Text type="secondary">{r.name}</Text>
      </Space>
    ) },
    { title: '运行时', dataIndex: 'runtime', key: 'runtime', width: 110 },
    { title: '地址', key: 'url', ellipsis: true, render: (_, r) => r.url || '-' },
    { title: '当前版本', dataIndex: 'currentVersion', key: 'current', width: 140, render: (v: string) => v || '-' },
    { title: '上一版本', dataIndex: 'previousVersion', key: 'previous', width: 140, render: (v: string) => v || '-' },
    { title: '审批', dataIndex: 'requiresApproval', key: 'approval', width: 90, render: (v: boolean) => (
      <Tag color={v ? 'orange' : 'default'}>{v ? '需审批' : '直达'}</Tag>
    ) },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      render: (v: string) => <Tag color={envColor(v)}>{v || '-'}</Tag>,
    },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 110,
      render: (_, r) => (
        hasPermission(PERMISSIONS.cdReleaseRollback) ? (
          <Popconfirm
            title={`回滚 ${r.code} 到 ${r.previousVersion || '—'}？`}
            description="将生成一条 rollback 运行记录并重新部署。"
            okText="回滚"
            disabled={!r.previousVersion}
            onConfirm={() => rollback.mutate(r.code)}
          >
            <Button size="small" danger disabled={!r.previousVersion} loading={rollback.isPending}>
              回滚
            </Button>
          </Popconfirm>
        ) : <Text type="secondary">-</Text>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {notice ? <Alert type="info" showIcon message={notice} closable onClose={() => setNotice('')} /> : null}

      <Row gutter={16}>
        <Col span={6}><Card><Statistic title="流水线" value={overviewQuery.data?.pipelines ?? 0} /></Card></Col>
        <Col span={6}><Card><Statistic title="环境" value={overviewQuery.data?.environments ?? 0} /></Card></Col>
        <Col span={6}><Card><Statistic title="待审批" value={overviewQuery.data?.pendingApprovals ?? 0} /></Card></Col>
        <Col span={6}><Card><Statistic title="近期运行" value={overviewQuery.data?.runs ?? 0} /></Card></Col>
      </Row>

      <Card
        title="流水线"
        extra={hasPermission(PERMISSIONS.cdPipelineManage) ? (
          <Button type="primary" onClick={() => { setEditing(null); setFormOpen(true); }}>
            新建流水线
          </Button>
        ) : null}
      >
        <Paragraph type="secondary">
          运行前由平台从 Git 仓库 clone 到 <Text code>work_dir/builds</Text> 再构建；Webhook 触发地址为
          {' '}<Text code>/api/webhooks/git/&lt;pipeline&gt;</Text>（网关 8085）。
        </Paragraph>
        <Table
          scroll={{ x: 'max-content' }}
          rowKey="code"
          size="small"
          loading={pipelinesQuery.isLoading}
          columns={pipelineColumns}
          dataSource={pipelinesQuery.data?.items ?? []}
          pagination={false}
          locale={{ emptyText: '暂无流水线' }}
        />
      </Card>

      <Card title="环境">
        <Table
          scroll={{ x: 'max-content' }}
          rowKey="code"
          size="small"
          loading={envsQuery.isLoading}
          columns={envColumns}
          dataSource={envsQuery.data?.items ?? []}
          pagination={false}
          locale={{ emptyText: '暂无环境' }}
        />
      </Card>

      <PipelineFormDrawer
        open={formOpen}
        initial={editing}
        onClose={() => setFormOpen(false)}
        onSaved={() => {
          void queryClient.invalidateQueries({ queryKey: ['cd', 'pipelines'] });
          void queryClient.invalidateQueries({ queryKey: ['cd', 'release-overview'] });
        }}
      />
    </Space>
  );
}
