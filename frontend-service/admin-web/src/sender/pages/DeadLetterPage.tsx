/**
 * 投递异常（死信）：投递层「主动放弃」一条消息时的台账。
 *
 * 异步投递没有调用方在等结果，失败只有两种落点——记录停在 failed，
 * 或者消息本身不合法连记录都建不出来。这里把两种都收进来看得见、能重投或明确忽略。
 */
import { useCallback, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { App, Button, Descriptions, Drawer, Select, Space, Tag, Typography } from 'antd';
import type { TableColumnsType } from 'antd';
import { useSearchParams } from 'react-router-dom';
import { deadLetterApi } from '@/sender/api/sender';
import { ListPageShell } from '@/shared/components/ListPageShell';
import { useDictOptions } from '@/shared/hooks/useDictOptions';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { usePermissions } from '@/shared/hooks/permission-context';
import { useTableQuery } from '@/shared/hooks/useTableQuery';
import type { DeadLetter } from '@/sender/types/sender';
import { PERMISSIONS } from '@/shared/types/permissions';

const { Text, Paragraph } = Typography;

/** 原因着色的兜底映射：字典里加了新原因也不至于渲染成空白。 */
const REASON_COLORS: Record<string, string> = {
  retry_exhausted: 'volcano',
  record_missing: 'magenta',
  payload_invalid: 'red',
  channel_unavailable: 'gold',
};

/** 状态着色：待处理要显眼，已处理弱化。 */
const STATUS_COLORS: Record<string, string> = {
  new: 'processing',
  requeued: 'success',
  discarded: 'default',
};

export default function DeadLetterPage() {
  const showNotification = useApiErrorNotification();
  const { modal, message } = App.useApp();
  const { hasPermission } = usePermissions();
  const canRequeue = hasPermission(PERMISSIONS.senderDeadLetterRequeue);
  const canDiscard = hasPermission(PERMISSIONS.senderDeadLetterDiscard);
  const [searchParams, setSearchParams] = useSearchParams();
  const [detail, setDetail] = useState<DeadLetter | null>(null);

  const reasonDict = useDictOptions('dead_reason');
  const statusDict = useDictOptions('dead_status');

  const tableQuery = useTableQuery({
    domain: 'sender-dead-letters',
    fetcher: (currentPage, pageSize, keyword, filters) =>
      deadLetterApi.list({
        currentPage,
        pageSize,
        keyword,
        reason: filters.reason,
        status: filters.status,
      }),
    getItems: (res) => res.deadLetters,
    filterKeys: ['reason', 'status'],
  });

  const setFilter = useCallback(
    (key: string, value?: string) => {
      const next = new URLSearchParams(searchParams);
      if (!value) next.delete(key);
      else next.set(key, value);
      next.set('current_page', '1');
      setSearchParams(next, { replace: true });
    },
    [searchParams, setSearchParams],
  );

  const requeueMutation = useMutation({ mutationFn: (id: string) => deadLetterApi.requeue(id) });
  const discardMutation = useMutation({ mutationFn: (id: string) => deadLetterApi.discard(id) });

  const handleRequeue = (row: DeadLetter) => {
    modal.confirm({
      title: '重投这条消息？',
      content: `接收对象：${row.recipient || '—'}。会把关联的发送记录重置为待发送并重新排队，重试次数清零。`,
      okText: '重投',
      onOk: async () => {
        try {
          await requeueMutation.mutateAsync(row.id);
          await tableQuery.refresh();
          message.success('已重新排队，可在发送记录里看投递结果');
        } catch (error) {
          showNotification(error, '重投失败');
          throw error;
        }
      },
    });
  };

  const handleDiscard = (row: DeadLetter) => {
    modal.confirm({
      title: '忽略这条异常？',
      content: '只改变台账状态，不会重投。忽略后不再出现在「待处理」筛选里。',
      okText: '忽略',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await discardMutation.mutateAsync(row.id);
          await tableQuery.refresh();
          message.success('已忽略');
        } catch (error) {
          showNotification(error, '忽略失败');
          throw error;
        }
      },
    });
  };

  const columns: TableColumnsType<DeadLetter> = [
    {
      title: '发生时间', dataIndex: 'createTime', key: 'createTime', width: 155,
      render: (v: string) => (v ? v.replace('T', ' ').slice(0, 19) : '—'),
    },
    {
      title: '原因', dataIndex: 'reason', key: 'reason', width: 110,
      render: (v: string) => <Tag color={REASON_COLORS[v] ?? 'default'}>{reasonDict.labelOf(v)}</Tag>,
    },
    {
      title: '接收对象', dataIndex: 'recipient', key: 'recipient', width: 150, ellipsis: true,
      render: (v: string) => v || '—',
    },
    {
      title: '模板', dataIndex: 'templateCode', key: 'templateCode', width: 95, ellipsis: true,
      render: (v: string) => v || '—',
    },
    {
      title: '渠道', dataIndex: 'channel', key: 'channel', width: 95, ellipsis: true,
      render: (v: string) => v || '—',
    },
    {
      title: '自动重试', dataIndex: 'retryCount', key: 'retryCount', width: 80,
      render: (v?: number) => `${v ?? 0} 次`,
    },
    {
      // 错误信息最长：固定宽度 + ellipsis，悬停看全文，避免把表格撑出横向滚动。
      title: '放弃原因', dataIndex: 'error', key: 'error', width: 200,
      render: (v: string) => (
        <Paragraph ellipsis={{ rows: 1, tooltip: v }} style={{ margin: 0, maxWidth: 185 }}>
          <Text type="danger">{v || '—'}</Text>
        </Paragraph>
      ),
    },
    {
      title: '状态', dataIndex: 'status', key: 'status', width: 85,
      render: (v: string) => <Tag color={STATUS_COLORS[v] ?? 'default'}>{statusDict.labelOf(v)}</Tag>,
    },
    {
      title: '操作', key: 'actions', width: 165, fixed: 'right',
      render: (_: unknown, row) => (
        <Space size={4}>
          <Button type="link" size="small" onClick={() => setDetail(row)}>详情</Button>
          {row.status === 'new' && canRequeue ? (
            <Button
              type="link"
              size="small"
              disabled={!row.recordId}
              title={row.recordId ? undefined : '没有关联发送记录，无法重投'}
              onClick={() => handleRequeue(row)}
            >
              重投
            </Button>
          ) : null}
          {row.status === 'new' && canDiscard ? (
            <Button type="link" size="small" danger onClick={() => handleDiscard(row)}>忽略</Button>
          ) : null}
        </Space>
      ),
    },
  ];

  return (
    <div>
      <ListPageShell<DeadLetter>
        columns={columns}
        tableQuery={tableQuery}
        searchPlaceholder="搜索接收对象 / 模板"
        keyword={searchParams.get('keyword') ?? ''}
        onSearch={tableQuery.setKeyword}
        emptyDescription="没有投递异常：消息都被正常投递或仍在自动重试"
        extraActions={
          <Space wrap>
            <Select
              allowClear
              placeholder="按原因筛选"
              style={{ width: 160 }}
              value={searchParams.get('reason') ?? undefined}
              onChange={(value) => setFilter('reason', value)}
              options={reasonDict.allOptions}
            />
            <Select
              allowClear
              placeholder="按状态筛选"
              style={{ width: 140 }}
              value={searchParams.get('status') ?? undefined}
              onChange={(value) => setFilter('status', value)}
              options={statusDict.allOptions}
            />
          </Space>
        }
      />
      <Text type="secondary" style={{ fontSize: 12 }}>
        自动重试耗尽的记录会停在这里；重投会复用原发送记录重新排队，结果回发送记录查看
      </Text>

      <Drawer title="投递异常详情" open={!!detail} onClose={() => setDetail(null)} width={640}>
        {detail ? (
          <Descriptions column={1} size="small" bordered>
            <Descriptions.Item label="异常 id">{detail.id}</Descriptions.Item>
            <Descriptions.Item label="发生时间">
              {detail.createTime ? detail.createTime.replace('T', ' ').slice(0, 19) : '—'}
            </Descriptions.Item>
            <Descriptions.Item label="原因">
              <Tag color={REASON_COLORS[detail.reason] ?? 'default'}>{reasonDict.labelOf(detail.reason)}</Tag>
            </Descriptions.Item>
            <Descriptions.Item label="状态">
              <Tag color={STATUS_COLORS[detail.status] ?? 'default'}>{statusDict.labelOf(detail.status)}</Tag>
            </Descriptions.Item>
            <Descriptions.Item label="关联发送记录">{detail.recordId || '无（消息体非法或记录已删）'}</Descriptions.Item>
            <Descriptions.Item label="接收对象">{detail.recipient || '—'}</Descriptions.Item>
            <Descriptions.Item label="模板">{detail.templateCode || '—'}</Descriptions.Item>
            <Descriptions.Item label="渠道">{detail.channel || '—'}</Descriptions.Item>
            <Descriptions.Item label="自动重试">{detail.retryCount ?? 0} 次</Descriptions.Item>
            <Descriptions.Item label="放弃原因">
              <Text type="danger">{detail.error || '—'}</Text>
            </Descriptions.Item>
            {detail.payload ? (
              <Descriptions.Item label="原始消息体">
                <Paragraph copyable style={{ margin: 0, fontFamily: 'monospace', fontSize: 12, wordBreak: 'break-all' }}>
                  {detail.payload}
                </Paragraph>
              </Descriptions.Item>
            ) : null}
          </Descriptions>
        ) : null}
      </Drawer>
    </div>
  );
}
