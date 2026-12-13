import { useQuery } from '@tanstack/react-query';
import { Card, Space, Tag, Typography } from 'antd';
import { deliveryHealthApi } from '@/sender/api/sender';
import { usePermissions } from '@/shared/hooks/permission-context';
import { PERMISSIONS } from '@/shared/types/permissions';

const { Text } = Typography;

/** 秒数转紧凑可读：<1m 用秒，<1h 用分，再长用时分。 */
const humanSeconds = (seconds: number): string => {
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m`;
  return `${Math.floor(seconds / 3600)}h${Math.floor((seconds % 3600) / 60)}m`;
};

const clockOf = (value?: string): string => {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  return date.toLocaleTimeString('zh-CN', { hour12: false });
};

/**
 * 投递健康看板：一眼回答「队列堵不堵、消息发不出去、异常有没有人管」。
 * 队列深度来自 broker 的 passive 查询（不消费消息），记录计数来自发送记录表。
 * 30 秒自动刷新；没有 sender.health.get 权限的用户看不到（无权限时静默隐藏，不打扰主流程）。
 */
export default function DeliveryHealthCard() {
  const { hasPermission } = usePermissions();
  const canView = hasPermission(PERMISSIONS.senderHealthGet);
  const query = useQuery({
    queryKey: ['sender', 'delivery-health'],
    queryFn: deliveryHealthApi.get,
    enabled: canView,
    refetchInterval: 30 * 1000,
    staleTime: 0,
  });

  if (!canView) return null;

  const health = query.data;
  if (!health) {
    return (
      <Card size="small" style={{ marginBottom: 12 }}>
        <Space wrap>
          <Tag color={query.isError ? 'orange' : 'default'}>
            {query.isError ? '投递健康读取失败' : '投递健康加载中…'}
          </Tag>
          {query.isError ? <Text type="secondary">队列或服务暂不可达，稍后自动重试</Text> : null}
        </Space>
      </Card>
    );
  }

  const mainQueue = health.queues.find((item) => item.name.endsWith('sender.dispatch'));
  const retryWait = health.queues
    .filter((item) => item.name.includes('sender.retry.'))
    .reduce((sum, item) => sum + (item.messages || 0), 0);
  const deadQueue = health.queues.find((item) => item.name.endsWith('sender.dead'));
  const backlog = mainQueue?.messages ?? 0;
  const oldest = health.oldestPendingSeconds ?? 0;

  return (
    <Card size="small" style={{ marginBottom: 12 }} title="投递健康">
      <Space size={[8, 8]} wrap>
        <Tag color={health.queueAvailable ? 'green' : 'orange'}>
          {health.queueAvailable ? '队列可观测' : '队列不可观测'}
        </Tag>
        {health.queueAvailable ? (
          <>
            <Tag color={backlog > 50 ? 'red' : 'default'}>主队列 {backlog} 条</Tag>
            <Tag>消费者 {mainQueue?.consumers ?? 0} 个</Tag>
            <Tag color={retryWait > 0 ? 'gold' : 'default'}>重试等待 {retryWait} 条</Tag>
            <Tag color={(deadQueue?.messages ?? 0) > 0 ? 'red' : 'default'}>
              死信队列 {deadQueue?.messages ?? 0} 条
            </Tag>
          </>
        ) : (
          <Text type="secondary">{health.queueError || '队列不可读'}</Text>
        )}
        <Tag>待发送 {health.pending}</Tag>
        <Tag color={health.retrying > 0 ? 'gold' : 'default'}>重试中 {health.retrying}</Tag>
        <Tag color={health.failed > 0 ? 'red' : 'default'}>失败 {health.failed}</Tag>
        <Tag color={health.deadNew > 0 ? 'red' : 'default'}>异常待处理 {health.deadNew}</Tag>
        <Tag color={oldest > 300 ? 'red' : 'default'}>最老滞留 {humanSeconds(oldest)}</Tag>
      </Space>
      <div>
        <Text type="secondary" style={{ fontSize: 12 }}>
          每 30 秒自动刷新 · 最近采集 {clockOf(health.checkedAt)}
        </Text>
      </div>
    </Card>
  );
}
