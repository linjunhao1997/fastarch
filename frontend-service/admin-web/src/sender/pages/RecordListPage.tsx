import { useCallback, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Drawer,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Typography,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { channelApi, messageApi, templateApi } from '@/sender/api/sender';
import { ListPageShell } from '@/shared/components/ListPageShell';
import { StatusTag } from '@/shared/components/StatusTag';
import { useConfirmDelete } from '@/shared/components/ConfirmDelete';
import { useDictOptions } from '@/shared/hooks/useDictOptions';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { usePermissions } from '@/shared/hooks/permission-context';
import { useSubmitLock } from '@/shared/hooks/useSubmitLock';
import { useTableQuery } from '@/shared/hooks/useTableQuery';
import { useSearchParams } from 'react-router-dom';
import type { MessageRecord, SendMessageRequest } from '@/sender/types/sender';
import { PERMISSIONS } from '@/shared/types/permissions';

const { Text, Paragraph } = Typography;

// 历史数据里的渠道写法（mail/email、inbox/im、test）保留中文兜底；真实渠道名走「渠道管理」。
const LEGACY_CHANNEL_LABELS: Record<string, string> = {
  email: '邮件',
  mail: '邮件',
  sms: '短信',
  inbox: '站内信',
  im: '站内信',
  test: '测试',
};

interface SendFormValues {
  recipient: string;
  templateCode?: string;
  content: string;
  channel?: string;
}

/** 发送记录列表 + 发送表单（模拟投递 pending→sent） */
export default function RecordListPage() {
  const showNotification = useApiErrorNotification();
  const confirmDelete = useConfirmDelete();
  const { modal, message } = App.useApp();
  const { hasPermission } = usePermissions();
  const canSend = hasPermission(PERMISSIONS.senderRecordSend);
  const canDelete = hasPermission(PERMISSIONS.senderRecordDelete);
  const { isSubmitting, run } = useSubmitLock();
  const [form] = Form.useForm<SendFormValues>();
  const [sendOpen, setSendOpen] = useState(false);
  const [detail, setDetail] = useState<MessageRecord | null>(null);
  const [searchParams, setSearchParams] = useSearchParams();
  const watchedContent = Form.useWatch('content', form);
  const watchedTemplateCode = Form.useWatch('templateCode', form);

  // 状态选项走字典 send_status：新增状态只要在字典管理里配，页面自动出现。
  const statusDict = useDictOptions('send_status');

  // 渠道只能选「渠道管理」里启用的真实渠道，避免选到只留痕的测试类型后显示已发送但没投出去。
  const channelsQuery = useQuery({
    queryKey: ['sender', 'channel-options'],
    queryFn: () => channelApi.list({ currentPage: 1, pageSize: 200 }),
    staleTime: 60 * 1000,
  });
  const allChannels = channelsQuery.data?.channels ?? [];
  const channelOptions = allChannels
    .filter((item) => item.enabled)
    .map((item) => ({ value: item.code, label: `${item.name}（${item.code}）` }));

  const channelLabel = (value?: string) => {
    if (!value) return '—';
    return allChannels.find((item) => item.code === value)?.name ?? LEGACY_CHANNEL_LABELS[value] ?? value;
  };

  const templatesQuery = useQuery({
    queryKey: ['sender', 'template-options'],
    queryFn: () => templateApi.list({ currentPage: 1, pageSize: 100 }),
    enabled: sendOpen,
    staleTime: 0,
  });
  const templates = templatesQuery.data?.templates ?? [];

  const tableQuery = useTableQuery({
    domain: 'sender-records',
    fetcher: (currentPage, pageSize, keyword, filters) =>
      messageApi.list({ currentPage, pageSize, keyword, sendStatus: filters.send_status }),
    getItems: (res) => res.records,
    filterKeys: ['send_status'],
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

  const sendMutation = useMutation({
    mutationFn: (values: SendFormValues) => messageApi.send(values as SendMessageRequest),
  });

  const handleSend = async () => {
    const values = await form.validateFields();
    await run(async () => {
      try {
        await sendMutation.mutateAsync(values);
        setSendOpen(false);
        form.resetFields();
        await tableQuery.refresh();
        message.success('消息已提交发送');
      } catch (error) {
        showNotification(error, '发送失败');
      }
    });
  };

  const handleTemplateChange = (code: string) => {
    const template = templates.find((item) => item.code === code);
    if (template) {
      form.setFieldValue('content', template.content);
    }
  };

  const handleRetry = (record: MessageRecord) => {
    modal.confirm({
      title: '重新发送这条消息？',
      content: `接收对象：${record.recipient}。会复用这条记录、重置重试次数后重新排队投递。`,
      okText: '重新发送',
      onOk: async () => {
        try {
          await messageApi.resend(record.id);
          await tableQuery.refresh();
          message.success('已重新排队投递');
        } catch (error) {
          showNotification(error, '重试失败');
          throw error;
        }
      },
    });
  };

  const handleDelete = (record: MessageRecord) => {
    confirmDelete({
      entityType: '发送记录',
      entityName: record.recipient,
      onDelete: async () => {
        try {
          await messageApi.delete(record.id);
          await tableQuery.refresh();
        } catch (error) {
          showNotification(error, '删除失败');
          throw error;
        }
      },
    });
  };

  const columns: TableColumnsType<MessageRecord> = [
    { title: '接收对象', dataIndex: 'recipient', key: 'recipient', width: 150 },
    {
      title: '模板', dataIndex: 'templateCode', key: 'templateCode', width: 110,
      render: (v: string) => v || '-',
    },
    {
      title: '内容', dataIndex: 'content', key: 'content',
      render: (v: string) => (
        <Paragraph ellipsis={{ rows: 1, tooltip: v }} style={{ margin: 0 }}>{v}</Paragraph>
      ),
    },
    { title: '渠道', dataIndex: 'channel', key: 'channel', width: 80, render: (v: string) => channelLabel(v) },
    {
      title: '状态', dataIndex: 'sendStatus', key: 'sendStatus', width: 100,
      render: (v: string, r) => (
        <Space direction="vertical" size={0}>
          <StatusTag status={v} />
          {(v === 'failed' || v === 'retrying') && (r.failReason || r.lastError) ? (
            <Paragraph
              ellipsis={{ rows: 1, tooltip: `${r.failReason || r.lastError}${r.retryCount ? `（已重试 ${r.retryCount} 次）` : ''}` }}
              style={{ margin: 0, maxWidth: 200, fontSize: 12 }}
            >
              <Text type={v === 'failed' ? 'danger' : 'warning'}>
                {r.retryCount ? `重试 ${r.retryCount} 次：` : ''}{r.failReason || r.lastError}
              </Text>
            </Paragraph>
          ) : null}
        </Space>
      ),
    },
    {
      title: '发送时间', dataIndex: 'createTime', key: 'createTime', width: 160,
      // 窄屏（<1200px）先隐藏时间列，避免固定操作列压住状态/时间；宽屏照常显示。
      responsive: ['xl'],
      render: (v: string) => (v ? new Date(v).toLocaleString() : '-'),
    },
    {
      title: '操作', key: 'action', fixed: 'right', width: 150,
      render: (_, record) => (
        <Space size={0}>
          <Button type="link" size="small" onClick={() => setDetail(record)}>详情</Button>
          {canSend && record.sendStatus === 'failed' ? (
            <Button type="link" size="small" onClick={() => handleRetry(record)}>重试</Button>
          ) : null}
          {canDelete ? (
            <Button type="link" danger size="small" onClick={() => handleDelete(record)}>删除</Button>
          ) : null}
        </Space>
      ),
    },
  ];

  return (
    <div>
      <ListPageShell<MessageRecord>
        columns={columns}
        tableQuery={tableQuery}
        searchPlaceholder="搜索接收对象 / 模板"
        keyword={searchParams.get('keyword') ?? ''}
        onSearch={tableQuery.setKeyword}
        emptyDescription="暂无发送记录"
        createLabel={canSend ? '发送消息' : undefined}
        onCreate={canSend ? () => {
          form.resetFields();
          setSendOpen(true);
        } : undefined}
        extraActions={
          <Select
            allowClear
            placeholder="按状态筛选"
            style={{ width: 140 }}
            value={searchParams.get('send_status') ?? undefined}
            onChange={(value) => setFilter('send_status', value)}
            options={statusDict.allOptions}
          />
        }
      />
      <Text type="secondary" style={{ fontSize: 12 }}>发送记录按当前应用隔离</Text>

      <Modal
        title="发送消息"
        open={sendOpen}
        onCancel={() => setSendOpen(false)}
        onOk={handleSend}
        okText="发送"
        confirmLoading={isSubmitting}
        destroyOnHidden
        width={620}
      >
        <Form form={form} layout="vertical" preserve={false}>
          <Form.Item name="recipient" label="接收对象" rules={[{ required: true, message: '请输入接收对象' }]}>
            <Input placeholder="地址或标识" />
          </Form.Item>
          <Form.Item name="templateCode" label="消息模板">
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              placeholder="选择模板后自动带入内容，也可不用模板"
              loading={templatesQuery.isLoading}
              onChange={handleTemplateChange}
              options={templates.map((template) => ({
                value: template.code,
                label: `${template.name}（${template.code}）`,
              }))}
            />
          </Form.Item>
          <Form.Item
            name="channel"
            label="渠道"
            extra="只有「渠道管理」里启用的渠道才会出现在这里；没配渠道时后端会直接拒绝发送。"
          >
            <Select
              allowClear
              placeholder={channelOptions.length ? '选择投递渠道' : '还没有启用的渠道，请先到「渠道管理」添加'}
              loading={channelsQuery.isLoading}
              options={channelOptions}
            />
          </Form.Item>
          <Form.Item
            name="content"
            label="消息内容"
            rules={[{ required: true, message: '请输入内容' }]}
            extra="模板变量如 {{name}} 需要在这里替换成实际值后再发送。"
          >
            <Input.TextArea rows={5} placeholder="渲染后的消息内容" />
          </Form.Item>
          {watchedContent ? (
            <Card size="small" title="发送预览" styles={{ body: { background: '#f8fafc' } }}>
              <Typography.Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap', fontSize: 13 }}>
                {watchedContent}
              </Typography.Paragraph>
              {/\{\{\s*[a-zA-Z0-9_.-]+\s*\}\}/.test(watchedContent) ? (
                <Alert
                  type="warning"
                  showIcon
                  style={{ marginTop: 8 }}
                  message="内容里还有未替换的变量，确认接收方能接受占位文本"
                />
              ) : null}
              {watchedTemplateCode ? (
                <Text type="secondary" style={{ fontSize: 12 }}>
                  来源模板：{watchedTemplateCode}
                </Text>
              ) : null}
            </Card>
          ) : null}
        </Form>
      </Modal>

      <Drawer
        title="投递详情"
        open={detail !== null}
        onClose={() => setDetail(null)}
        width={520}
      >
        {detail ? (
          <Space direction="vertical" size={14} style={{ width: '100%' }}>
            <Descriptions column={1} size="small" bordered>
              <Descriptions.Item label="接收对象">{detail.recipient}</Descriptions.Item>
              <Descriptions.Item label="模板">{detail.templateCode || '—'}</Descriptions.Item>
              <Descriptions.Item label="渠道">{channelLabel(detail.channel)}</Descriptions.Item>
              <Descriptions.Item label="状态">
                <StatusTag status={detail.sendStatus} />
              </Descriptions.Item>
              {detail.retryCount || detail.lastError ? (
                <Descriptions.Item label="自动重试">
                  {`${detail.retryCount ?? 0} 次`}
                  {/* 已发送时保留的 lastError 只作历史参考，不再显示成「当前错误」 */}
                  {detail.lastError && detail.sendStatus !== 'sent' ? (
                    <Text type="secondary" style={{ marginLeft: 8 }}>{detail.lastError}</Text>
                  ) : null}
                </Descriptions.Item>
              ) : null}
              <Descriptions.Item label="发送时间">
                {detail.createTime ? new Date(detail.createTime).toLocaleString() : '—'}
              </Descriptions.Item>
              <Descriptions.Item label="最后更新">
                {detail.updateTime ? new Date(detail.updateTime).toLocaleString() : '—'}
              </Descriptions.Item>
            </Descriptions>
            <Card size="small" title="消息内容">
              <Typography.Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>
                {detail.content || '（空）'}
              </Typography.Paragraph>
            </Card>
            {canSend && detail.sendStatus === 'failed' ? (
              <Button type="primary" onClick={() => handleRetry(detail)}>重新发送</Button>
            ) : null}
          </Space>
        ) : null}
      </Drawer>
    </div>
  );
}

