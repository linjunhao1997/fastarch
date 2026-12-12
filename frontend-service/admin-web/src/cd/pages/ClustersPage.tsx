/**
 * 集群管控面总览：集群清单与连通性、集群规模汇总、命名空间与节点。
 * 集群来自服务端配置（每个集群一份 kubeconfig），本页不提供运行时注册。
 */
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, Card, Col, Row, Space, Statistic, Table, Tabs, Tag, Typography } from 'antd';
import type { TableColumnsType } from 'antd';
import { clusterApi } from '@/cd/api/cd';
import type { Cluster, Namespace, Node } from '@/cd/types/cd';
import { usePermissions } from '@/shared/hooks/permission-context';
import { PERMISSIONS } from '@/shared/types/permissions';

const { Text } = Typography;

export default function ClustersPage() {
  const { hasPermission } = usePermissions();
  const [selected, setSelected] = useState('');

  const clustersQuery = useQuery({
    queryKey: ['cd', 'clusters'],
    queryFn: () => clusterApi.list(),
    enabled: hasPermission(PERMISSIONS.cdClusterList),
    refetchInterval: 30000,
  });

  const clusters = clustersQuery.data?.items ?? [];
  const current = selected || clusters.find((c) => c.isDefault)?.name || clusters[0]?.name || '';

  const summaryQuery = useQuery({
    queryKey: ['cd', 'cluster-summary', current],
    queryFn: () => clusterApi.summary(current),
    enabled: Boolean(current) && hasPermission(PERMISSIONS.cdClusterSummary),
    refetchInterval: 30000,
  });

  const namespacesQuery = useQuery({
    queryKey: ['cd', 'namespaces', current],
    queryFn: () => clusterApi.namespaces(current),
    enabled: Boolean(current) && hasPermission(PERMISSIONS.cdNamespaceList),
  });

  const nodesQuery = useQuery({
    queryKey: ['cd', 'nodes', current],
    queryFn: () => clusterApi.nodes(current),
    enabled: Boolean(current) && hasPermission(PERMISSIONS.cdNodeList),
  });

  const clusterColumns: TableColumnsType<Cluster> = [
    { title: '集群', dataIndex: 'name', key: 'name', render: (v: string, r) => (
      <Space>
        <Text strong>{v}</Text>
        {r.isDefault ? <Tag color="blue">默认</Tag> : null}
      </Space>
    ) },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      render: (v: string) => <Tag color={v === 'ok' ? 'green' : 'red'}>{v === 'ok' ? '可达' : '不可达'}</Tag>,
    },
    { title: '版本', dataIndex: 'version', key: 'version', width: 140, render: (v: string) => v || '-' },
    { title: 'API Server', dataIndex: 'server', key: 'server', ellipsis: true },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 100,
      render: (_, record) => (
        <a onClick={() => setSelected(record.name)}>查看概览</a>
      ),
    },
  ];

  const namespaceColumns: TableColumnsType<Namespace> = [
    { title: '命名空间', dataIndex: 'name', key: 'name' },
    { title: '状态', dataIndex: 'status', key: 'status', width: 140 },
    { title: '创建时间', dataIndex: 'created', key: 'created', width: 180 },
  ];

  const nodeColumns: TableColumnsType<Node> = [
    { title: '节点', dataIndex: 'name', key: 'name' },
    {
      title: '角色',
      dataIndex: 'roles',
      key: 'roles',
      width: 200,
      render: (roles: string[]) =>
        roles?.length ? (
          <Space size={2} wrap>
            {roles.map((r) => (
              <Tag key={r}>{r}</Tag>
            ))}
          </Space>
        ) : (
          '-'
        ),
    },
    { title: '状态', dataIndex: 'status', key: 'status', width: 110, render: (v: string) => <Tag color={v === 'Ready' ? 'green' : 'orange'}>{v}</Tag> },
    { title: '版本', dataIndex: 'version', key: 'version', width: 130 },
    { title: '内网 IP', dataIndex: 'internalIp', key: 'internalIp', width: 140 },
    { title: '容器运行时', dataIndex: 'containerRuntime', key: 'containerRuntime', width: 170 },
    { title: '创建时间', dataIndex: 'created', key: 'created', width: 170 },
    {
      title: '可调度',
      dataIndex: 'schedulable',
      key: 'schedulable',
      width: 100,
      render: (v: boolean) => (v ? <Tag color="green">是</Tag> : <Tag color="red">否</Tag>),
    },
  ];

  return (
    <Space direction="vertical" style={{ width: '100%' }} size={16}>
      {!hasPermission(PERMISSIONS.cdClusterList) ? (
        <Alert type="warning" showIcon message="当前账号未持有 cd.cluster.list 权限，无法查看集群。" />
      ) : (
        <Card size="small" title="集群" extra={<Text type="secondary">集群清单来自服务端配置，编辑 config.yaml 后重启生效</Text>}>
          <Table
            scroll={{ x: 'max-content' }}
            rowKey="name"
            size="small"
            columns={clusterColumns}
            dataSource={clusters}
            loading={clustersQuery.isLoading}
            pagination={false}
          />
        </Card>
      )}

      {current ? (
        <Card size="small" title={`概览 · ${current}`}>
          {summaryQuery.error ? (
            <Alert type="error" showIcon message={(summaryQuery.error as Error).message} />
          ) : null}
          <Row gutter={16}>
            <Col span={4}><Statistic title="节点" value={summaryQuery.data?.nodes ?? 0} /></Col>
            <Col span={4}><Statistic title="命名空间" value={summaryQuery.data?.namespaces ?? 0} /></Col>
            <Col span={4}><Statistic title="工作负载" value={summaryQuery.data?.workloads ?? 0} /></Col>
            <Col span={4}><Statistic title="Pod" value={summaryQuery.data?.pods ?? 0} /></Col>
            <Col span={4}><Statistic title="运行中 Pod" value={summaryQuery.data?.podsRunning ?? 0} /></Col>
            <Col span={4}>
              <Statistic title="版本" value={summaryQuery.data?.version ?? '-'} valueStyle={{ fontSize: 16 }} />
            </Col>
          </Row>
          <Text type="secondary" style={{ fontSize: 12 }}>{summaryQuery.data?.server}</Text>
        </Card>
      ) : null}

      {current ? (
        <Card size="small">
          <Tabs
            items={[
              {
                key: 'namespaces',
                label: '命名空间',
                children: hasPermission(PERMISSIONS.cdNamespaceList) ? (
                  <Table
                    scroll={{ x: 'max-content' }}
                    rowKey="name"
                    size="small"
                    columns={namespaceColumns}
                    dataSource={namespacesQuery.data?.items ?? []}
                    loading={namespacesQuery.isLoading}
                    pagination={{ pageSize: 12, showSizeChanger: false }}
                  />
                ) : (
                  <Alert type="warning" showIcon message="缺少 cd.namespace.list 权限" />
                ),
              },
              {
                key: 'nodes',
                label: '节点',
                children: hasPermission(PERMISSIONS.cdNodeList) ? (
                  <Table
                    scroll={{ x: 'max-content' }}
                    rowKey="name"
                    size="small"
                    columns={nodeColumns}
                    dataSource={nodesQuery.data?.items ?? []}
                    loading={nodesQuery.isLoading}
                    pagination={false}
                  />
                ) : (
                  <Alert type="warning" showIcon message="缺少 cd.node.list 权限" />
                ),
              },
            ]}
          />
        </Card>
      ) : null}
    </Space>
  );
}
