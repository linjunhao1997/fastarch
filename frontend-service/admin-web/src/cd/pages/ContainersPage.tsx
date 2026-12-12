/**
 * 容器管控面：宿主 Docker 上的容器列表与操作（启停、日志、一次性 exec、删除、详情）。
 * 权限：每个写入口都按 IAM 权限码隐藏（服务端同样 fail-closed 判码，前端只是 UX）。
 */
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Drawer,
  Flex,
  Input,
  Popconfirm,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { containerApi } from '@/cd/api/cd';
import type { Container, ContainerDetail } from '@/cd/types/cd';
import StreamLogDrawer from '@/cd/components/StreamLogDrawer';
import ExecModal from '@/cd/components/ExecModal';
import { PERMISSIONS } from '@/shared/types/permissions';
import { usePermissions } from '@/shared/hooks/permission-context';

const { Text } = Typography;

const STATE_COLOR: Record<string, string> = {
  running: 'green',
  exited: 'default',
  created: 'blue',
  paused: 'orange',
  restarting: 'gold',
};

const shortId = (id: string) => (id.length > 12 ? id.slice(0, 12) : id);

const formatPorts = (c: Container) =>
  c.ports?.length
    ? c.ports.map((p) => `${p.hostPort || '-'}→${p.containerPort}/${p.protocol || 'tcp'}`).join('，')
    : '-';

function ContainerDetailPanel({ id }: { id: string }) {
  const detail = useQuery({
    queryKey: ['cd', 'container', id],
    queryFn: () => containerApi.detail(id),
    enabled: Boolean(id),
  });
  if (detail.isLoading) return <Alert type="info" message="加载详情…" />;
  if (detail.error) return <Alert type="error" message={(detail.error as Error).message} />;
  const data = detail.data as ContainerDetail | undefined;
  if (!data) return null;
  const usage = data.usage;
  return (
    <Space direction="vertical" style={{ width: '100%' }} size={16}>
      <Descriptions column={2} size="small" bordered>
        <Descriptions.Item label="容器 ID" span={2}>
          <Text copyable>{data.summary?.id}</Text>
        </Descriptions.Item>
        <Descriptions.Item label="镜像">{data.summary?.image}</Descriptions.Item>
        <Descriptions.Item label="状态">{data.summary?.status}</Descriptions.Item>
        <Descriptions.Item label="启动时间">{data.startedAt || '-'}</Descriptions.Item>
        <Descriptions.Item label="结束时间">{data.finishedAt || '-'}</Descriptions.Item>
        <Descriptions.Item label="重启策略">{data.restartPolicy || '-'}</Descriptions.Item>
        <Descriptions.Item label="命令">{data.summary?.command || '-'}</Descriptions.Item>
        <Descriptions.Item label="CPU">
          {usage ? `${usage.cpuPercent.toFixed(2)} %` : '-'}
        </Descriptions.Item>
        <Descriptions.Item label="内存">
          {usage ? `${(usage.memoryUsage / 1024 / 1024).toFixed(1)} MiB / ${(usage.memoryLimit / 1024 / 1024).toFixed(1)} MiB` : '-'}
        </Descriptions.Item>
        <Descriptions.Item label="网络收发">
          {usage ? `↓${(usage.networkRx / 1024).toFixed(0)} KiB ↑${(usage.networkTx / 1024).toFixed(0)} KiB` : '-'}
        </Descriptions.Item>
        <Descriptions.Item label="磁盘读写">
          {usage ? `读 ${(usage.blockRead / 1024 / 1024).toFixed(1)} MiB / 写 ${(usage.blockWrite / 1024 / 1024).toFixed(1)} MiB` : '-'}
        </Descriptions.Item>
      </Descriptions>
      <Card size="small" title={`环境变量（${data.env.length}）`}>
        <Space direction="vertical" size={2} style={{ maxHeight: 240, overflow: 'auto', width: '100%' }}>
          {data.env.length === 0 ? <Text type="secondary">无</Text> : null}
          {data.env.map((e) => (
            <Text key={e.key} code style={{ fontSize: 12 }}>
              {e.key}={e.value}
            </Text>
          ))}
        </Space>
      </Card>
      <Card size="small" title={`挂载（${data.mounts.length}）`}>
        <Space direction="vertical" size={2} style={{ width: '100%' }}>
          {data.mounts.length === 0 ? <Text type="secondary">无</Text> : null}
          {data.mounts.map((m) => (
            <Text key={`${m.source}-${m.destination}`} style={{ fontSize: 12 }}>
              {m.source} → {m.destination} ({m.type}
              {m.readOnly ? '，只读' : ''})
            </Text>
          ))}
        </Space>
      </Card>
    </Space>
  );
}

export default function ContainersPage() {
  const qc = useQueryClient();
  const { message } = App.useApp();
  const { hasPermission } = usePermissions();
  const [all, setAll] = useState(true);
  const [keyword, setKeyword] = useState('');
  const [logsTarget, setLogsTarget] = useState<Container | null>(null);
  const [execTarget, setExecTarget] = useState<Container | null>(null);
  const [detailId, setDetailId] = useState('');

  const listQuery = useQuery({
    queryKey: ['cd', 'containers', all, keyword],
    queryFn: () => containerApi.list(all, keyword),
    refetchInterval: 15000,
  });

  const invalidate = () => qc.invalidateQueries({ queryKey: ['cd', 'containers'] });

  const action = useMutation({
    mutationFn: async ({ id, name }: { id: string; name: 'start' | 'stop' | 'restart' | 'remove' }) => {
      if (name === 'start') return containerApi.start(id);
      if (name === 'stop') return containerApi.stop(id);
      if (name === 'restart') return containerApi.restart(id);
      return containerApi.remove(id, true);
    },
    onSuccess: async () => {
      message.success('操作已提交');
      await invalidate();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const columns: TableColumnsType<Container> = [
    {
      title: '名称',
      dataIndex: 'name',
      key: 'name',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Text strong>{record.name}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>{shortId(record.id)}</Text>
        </Space>
      ),
    },
    {
      title: '镜像',
      dataIndex: 'image',
      key: 'image',
      ellipsis: true,
      render: (v: string) => <Text style={{ fontSize: 12 }}>{v}</Text>,
    },
    {
      title: '状态',
      dataIndex: 'state',
      key: 'state',
      width: 150,
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Tag color={STATE_COLOR[record.state] ?? 'default'}>{record.state}</Tag>
          <Text type="secondary" style={{ fontSize: 12 }}>{record.status}</Text>
        </Space>
      ),
    },
    { title: '端口', key: 'ports', width: 180, render: (_, record) => formatPorts(record) },
    { title: '创建', dataIndex: 'created', key: 'created', width: 170 },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 260,
      render: (_, record) => (
        <Space size={4} wrap>
          {record.state === 'running' ? (
            hasPermission(PERMISSIONS.cdContainerStop) ? (
              <Button size="small" onClick={() => action.mutate({ id: record.id, name: 'stop' })}>
                停止
              </Button>
            ) : null
          ) : hasPermission(PERMISSIONS.cdContainerStart) ? (
            <Button size="small" onClick={() => action.mutate({ id: record.id, name: 'start' })}>
              启动
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdContainerRestart) ? (
            <Button size="small" onClick={() => action.mutate({ id: record.id, name: 'restart' })}>
              重启
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdContainerLogs) ? (
            <Button size="small" type="link" onClick={() => setLogsTarget(record)}>
              日志
            </Button>
          ) : null}
          {hasPermission(PERMISSIONS.cdContainerExec) ? (
            <Button size="small" type="link" onClick={() => setExecTarget(record)}>
              执行
            </Button>
          ) : null}
          <Button size="small" type="link" onClick={() => setDetailId(record.id)}>
            详情
          </Button>
          {hasPermission(PERMISSIONS.cdContainerRemove) ? (
            <Popconfirm
              title="删除容器"
              description="将强制删除该容器（运行中会被停止后删除），确认？"
              onConfirm={() => action.mutate({ id: record.id, name: 'remove' })}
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

  return (
    <Space direction="vertical" style={{ width: '100%' }} size={16}>
      <Card
        size="small"
        title="容器"
        extra={
          <Flex gap={12} align="center" wrap>
            <Text type="secondary">显示已停止</Text>
            <Switch checked={all} onChange={setAll} size="small" />
            <Input.Search
              allowClear
              placeholder="按名称/镜像过滤"
              style={{ width: 220 }}
              onSearch={setKeyword}
            />
            <Button onClick={() => invalidate()} loading={listQuery.isFetching}>
              刷新
            </Button>
          </Flex>
        }
      >
        <Table
          scroll={{ x: 'max-content' }}
          rowKey="id"
          size="small"
          columns={columns}
          dataSource={listQuery.data?.items ?? []}
          loading={listQuery.isLoading}
          pagination={{ pageSize: 12, showSizeChanger: false }}
        />
      </Card>

      <StreamLogDrawer
        title={`容器日志 · ${logsTarget?.name ?? ''}`}
        open={Boolean(logsTarget)}
        onClose={() => setLogsTarget(null)}
        hint="默认读取最后 200 行并持续跟随；关闭抽屉即断开日志流。"
        start={(onLine) => {
          const target = logsTarget;
          if (!target) return { abort: () => {}, done: Promise.resolve() };
          return containerApi.logs(target.id, { tail: 200, follow: true }, (l) =>
            onLine(`[${l.stream}] ${l.line}`),
          );
        }}
      />

      <ExecModal
        open={Boolean(execTarget)}
        title={`容器内执行 · ${execTarget?.name ?? ''}`}
        onClose={() => setExecTarget(null)}
        run={(command) => containerApi.exec(execTarget?.id ?? '', command, 60)}
      />

      <Drawer
        title="容器详情"
        open={Boolean(detailId)}
        onClose={() => setDetailId('')}
        width={720}
        destroyOnClose
      >
        {detailId ? <ContainerDetailPanel id={detailId} /> : null}
      </Drawer>
    </Space>
  );
}
