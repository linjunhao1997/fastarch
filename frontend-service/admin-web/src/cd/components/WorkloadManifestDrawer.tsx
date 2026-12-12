/**
 * 工作负载清单对照抽屉：左边是 cd 里登记的期望状态渲染出的 YAML，
 * 右边是集群里真实对象的 YAML，外加一份粗粒度差异列表。
 * 目的是回答「我配的」和「跑着的」到底差在哪，而不是把 K8s 对象整份抄出来。
 */
import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, App, Button, Descriptions, Drawer, Flex, Space, Spin, Tabs, Tag, Typography } from 'antd';
import { clusterApi } from '@/cd/api/cd';
import type { Workload } from '@/cd/types/cd';
import WorkloadSpecModal from '@/cd/components/WorkloadSpecModal';
import { PERMISSIONS } from '@/shared/types/permissions';
import { usePermissions } from '@/shared/hooks/permission-context';

const { Text } = Typography;

interface Props {
  open: boolean;
  cluster: string;
  target: Workload | null;
  onClose: () => void;
}

interface DiffLine {
  kind: 'desired' | 'actual';
  line: string;
}

const splitLines = (raw: string) =>
  raw
    .split('\n')
    .map((l) => l.replace(/\s+$/, ''))
    .filter((l) => l.trim() !== '' && l.trim() !== '---');

/** 逐行计数做差集：忽略顺序与空行，足够看出镜像/端口/副本这类配置漂移。 */
const diffLines = (desired: string, actual: string): DiffLine[] => {
  const count = (arr: string[]) => {
    const m = new Map<string, number>();
    arr.forEach((l) => m.set(l, (m.get(l) ?? 0) + 1));
    return m;
  };
  const d = count(splitLines(desired));
  const a = count(splitLines(actual));
  const consume = (from: Map<string, number>, to: Map<string, number>) => {
    const rest: string[] = [];
    from.forEach((n, line) => {
      const matched = Math.min(n, to.get(line) ?? 0);
      if (matched > 0) to.set(line, (to.get(line) ?? 0) - matched);
      for (let i = matched; i < n; i += 1) rest.push(line);
    });
    return rest;
  };
  const onlyDesired = consume(new Map(d), a);
  const onlyActual = consume(new Map(a), new Map(d));
  return [
    ...onlyDesired.map((line) => ({ kind: 'desired' as const, line })),
    ...onlyActual.map((line) => ({ kind: 'actual' as const, line })),
  ];
};

export default function WorkloadManifestDrawer({ open, cluster, target, onClose }: Props) {
  const { message } = App.useApp();
  const { hasPermission } = usePermissions();
  const [tab, setTab] = useState('desired');
  const [editOpen, setEditOpen] = useState(false);

  const manifestQuery = useQuery({
    queryKey: ['cd', 'workload-manifest', cluster, target?.namespace, target?.name, target?.kind],
    queryFn: () => clusterApi.workloadManifest(cluster, target!.namespace, target!.name, target!.kind),
    enabled: open && Boolean(cluster && target?.name),
  });

  const data = manifestQuery.data;
  const diff = useMemo(
    () => diffLines(data?.desiredYaml ?? '', data?.actualYaml ?? ''),
    [data?.desiredYaml, data?.actualYaml],
  );

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      message.success('已复制到剪贴板');
    } catch {
      message.error('复制失败，请手动选择文本');
    }
  };

  const yamlBlock = (text: string) => (
    <Space direction="vertical" style={{ width: '100%' }}>
      <Flex justify="flex-end">
        <Button size="small" onClick={() => copy(text)} disabled={!text}>
          复制
        </Button>
      </Flex>
      <pre
        style={{
          margin: 0,
          padding: 12,
          background: '#0f172a',
          color: '#e2e8f0',
          borderRadius: 6,
          fontSize: 12,
          lineHeight: 1.6,
          maxHeight: 520,
          overflow: 'auto',
        }}
      >
        {text || '（空）'}
      </pre>
    </Space>
  );

  return (
    <Drawer
      title={`清单对照 · ${target?.name ?? ''}`}
      open={open}
      onClose={onClose}
      width={980}
      destroyOnClose
      extra={
        hasPermission(PERMISSIONS.cdWorkloadSpecUpdate) ? (
          <Button type="primary" size="small" onClick={() => setEditOpen(true)} disabled={!target?.name}>
            编辑期望状态
          </Button>
        ) : null
      }
    >
      <Spin spinning={manifestQuery.isLoading}>
        <Space direction="vertical" style={{ width: '100%' }} size={16}>
          <Descriptions size="small" column={2} bordered>
            <Descriptions.Item label="工作负载">
              {target?.namespace} / {target?.name}
            </Descriptions.Item>
            <Descriptions.Item label="类型">
              <Tag color="blue">{target?.kind || 'deployment'}</Tag>
            </Descriptions.Item>
            <Descriptions.Item label="期望状态来源">
              {data?.specFound ? (
                <Tag color={data.source === 'pipeline' ? 'green' : 'geekblue'}>
                  {data.source === 'pipeline' ? '流水线发布（cd 负责 apply）' : '平台登记（kubectl apply）'}
                </Tag>
              ) : (
                <Tag>未登记（仅回读实际对象）</Tag>
              )}
            </Descriptions.Item>
            <Descriptions.Item label="期望副本 / 端口">
              {data?.specFound ? `${data.desiredReplicas} / ${data.containerPort}` : '-'}
            </Descriptions.Item>
            <Descriptions.Item label="期望镜像" span={2}>
              <Text style={{ fontSize: 12 }} copyable={Boolean(data?.image)}>
                {data?.image || '-'}
              </Text>
            </Descriptions.Item>
          </Descriptions>

          {!data?.specFound ? (
            <Alert
              type="info"
              showIcon
              message="cd 里没有这个工作负载的期望状态"
              description="副本数、端口这些通用配置还没登记，所以只能看到集群里的实际对象。平台自身服务按方案 A 只登记不托管；流水线发布的应用会在发布时自动写入。"
            />
          ) : null}

          <Tabs
            activeKey={tab}
            onChange={setTab}
            items={[
              {
                key: 'desired',
                label: '期望 YAML',
                children: data?.desiredYaml
                  ? yamlBlock(data.desiredYaml)
                  : <Alert type="warning" showIcon message="没有可渲染的期望清单（未登记，或该类型不由 cd 渲染）" />,
              },
              { key: 'actual', label: '实际 YAML', children: yamlBlock(data?.actualYaml ?? '') },
              {
                key: 'diff',
                label: `差异（${diff.length}）`,
                children: (
                  <Space direction="vertical" style={{ width: '100%' }}>
                    <Text type="secondary">
                      粗粒度逐行对照（忽略顺序）：绿色只在期望里，橙色只在实际里。集群注入的默认值
                      （uid、resourceVersion 等）也会出现，属正常噪声。
                    </Text>
                    {diff.length === 0 ? (
                      <Alert type="success" showIcon message="两边逐行完全一致" />
                    ) : (
                      <pre
                        style={{
                          margin: 0,
                          padding: 12,
                          background: '#0f172a',
                          borderRadius: 6,
                          fontSize: 12,
                          lineHeight: 1.6,
                          maxHeight: 520,
                          overflow: 'auto',
                        }}
                      >
                        {diff.map((d, i) => (
                          <div
                            key={`${d.kind}-${i}`}
                            style={{ color: d.kind === 'desired' ? '#4ade80' : '#fb923c' }}
                          >
                            {d.kind === 'desired' ? '+ ' : '- '}
                            {d.line}
                          </div>
                        ))}
                      </pre>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        </Space>
      </Spin>

      <WorkloadSpecModal
        open={editOpen}
        cluster={cluster}
        namespace={target?.namespace ?? ''}
        name={target?.name ?? ''}
        kind={target?.kind}
        onClose={() => setEditOpen(false)}
      />
    </Drawer>
  );
}
