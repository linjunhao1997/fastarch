/**
 * 发送渠道管理（sender.v1 ChannelService）：配置可投递的出口（IM webhook / 邮件 / 短信 / 测试）。
 * 发送记录的 channel 就是这里的 code；密钥只写不读，编辑时留空表示保留原密钥。
 */
import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Alert, Button, Form, Input, Modal, Select, Space, Switch, Tag, Typography } from 'antd';
import type { TableColumnsType } from 'antd';
import { useSearchParams } from 'react-router-dom';
import { channelApi } from '@/sender/api/sender';
import type { MessageChannel } from '@/sender/types/sender';
import { ListPageShell } from '@/shared/components/ListPageShell';
import { useConfirmDelete } from '@/shared/components/ConfirmDelete';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { usePermissions } from '@/shared/hooks/permission-context';
import { useSubmitLock } from '@/shared/hooks/useSubmitLock';
import { useTableQuery } from '@/shared/hooks/useTableQuery';
import { PERMISSIONS } from '@/shared/types/permissions';

const { Text } = Typography;

interface ChannelFormValues {
  code: string;
  name: string;
  type: string;
  webhookUrl?: string;
  secret?: string;
  enabled: boolean;
  remark?: string;
}

// 当前真实可投递的类型：飞书群机器人、通用 Webhook。邮件/短信等只留后端类型位，先不在控制台暴露，
// 免得选了之后记录显示 sent 但其实没投出去。
const TYPE_OPTIONS = [
  { value: 'feishu', label: '飞书群机器人' },
  { value: 'webhook', label: '通用 Webhook' },
];

// 历史数据的类型仍要能正常显示，不能露出原始 code。
const LEGACY_TYPE_LABELS: Record<string, string> = {
  im: 'IM（通用，历史）',
  email: '邮件（历史）',
  sms: '短信（历史）',
  test: '测试（仅留痕）',
};

const typeLabel = (type: string) =>
  TYPE_OPTIONS.find((o) => o.value === type)?.label ?? LEGACY_TYPE_LABELS[type] ?? type;

export default function ChannelsPage() {
  const showNotification = useApiErrorNotification();
  const confirmDelete = useConfirmDelete();
  const { hasPermission } = usePermissions();
  const canCreate = hasPermission(PERMISSIONS.senderChannelCreate);
  const canUpdate = hasPermission(PERMISSIONS.senderChannelUpdate);
  const canDelete = hasPermission(PERMISSIONS.senderChannelDelete);
  const { isSubmitting, run } = useSubmitLock();
  const [form] = Form.useForm<ChannelFormValues>();
  const [editing, setEditing] = useState<MessageChannel | null>(null);
  const [open, setOpen] = useState(false);
  const [type, setType] = useState('');
  const [searchParams] = useSearchParams();

  const tableQuery = useTableQuery({
    domain: 'sender-channels',
    fetcher: (currentPage, pageSize, keyword) => channelApi.list({ currentPage, pageSize, keyword, type }),
    getItems: (res) => res.channels,
  });

  const saveMutation = useMutation({
    mutationFn: async (values: ChannelFormValues) => {
      if (editing) {
        await channelApi.update(editing.id, {
          ...values,
          id: editing.id,
          version: editing.version,
        });
      } else {
        await channelApi.create(values);
      }
    },
  });

  const openCreate = () => {
    setEditing(null);
    form.resetFields();
    form.setFieldsValue({ type: 'feishu', enabled: true });
    setOpen(true);
  };

  const openEdit = (record: MessageChannel) => {
    setEditing(record);
    form.setFieldsValue({
      code: record.code,
      name: record.name,
      type: record.type,
      webhookUrl: record.webhookUrl,
      secret: '',
      enabled: record.enabled,
      remark: record.remark,
    });
    setOpen(true);
  };

  const handleSave = async () => {
    const values = await form.validateFields();
    await run(async () => {
      try {
        await saveMutation.mutateAsync({ ...values, secret: values.secret?.trim() ?? '' });
        setOpen(false);
        await tableQuery.refresh();
      } catch (error) {
        showNotification(error, '保存失败');
      }
    });
  };

  const handleDelete = (record: MessageChannel) => {
    confirmDelete({
      entityType: '发送渠道',
      entityName: record.name,
      onDelete: async () => {
        try {
          await channelApi.delete(record.id);
          await tableQuery.refresh();
        } catch (error) {
          showNotification(error, '删除失败');
          throw error;
        }
      },
    });
  };

  const columns: TableColumnsType<MessageChannel> = [
    { title: '编码', dataIndex: 'code', key: 'code', width: 130 },
    { title: '名称', dataIndex: 'name', key: 'name', width: 150 },
    { title: '类型', dataIndex: 'type', key: 'type', width: 190, render: (v: string) => typeLabel(v) },
    {
      title: '投递地址', dataIndex: 'webhookUrl', key: 'webhookUrl', ellipsis: true,
      render: (v: string) => v || '-',
    },
    {
      title: '密钥', dataIndex: 'secretConfigured', key: 'secret', width: 90,
      render: (v: boolean) => (v ? <Tag color="green">已配置</Tag> : <Tag>未配置</Tag>),
    },
    {
      title: '状态', dataIndex: 'enabled', key: 'enabled', width: 90,
      render: (v: boolean) => <Tag color={v ? 'green' : 'default'}>{v ? '启用' : '停用'}</Tag>,
    },
    { title: '备注', dataIndex: 'remark', key: 'remark', render: (v: string) => v || '-' },
    {
      title: '操作', key: 'action', fixed: 'right', width: 150,
      render: (_, record) => (
        <Space size="small">
          {canUpdate ? <Button type="link" size="small" onClick={() => openEdit(record)}>编辑</Button> : null}
          {canDelete ? (
            <Button type="link" danger size="small" onClick={() => handleDelete(record)}>删除</Button>
          ) : null}
        </Space>
      ),
    },
  ];

  const watchType = Form.useWatch('type', form);

  return (
    <div>
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 12 }}
        message="发送渠道是消息中心的出口配置：发送消息时 channel 填这里的编码，就会按渠道真实投递并留下发送记录。"
      />
      <ListPageShell<MessageChannel>
        columns={columns}
        tableQuery={tableQuery}
        searchPlaceholder="搜索编码 / 名称"
        keyword={searchParams.get('keyword') ?? ''}
        onSearch={tableQuery.setKeyword}
        extraActions={(
          <Select
            allowClear
            placeholder="按类型筛选"
            style={{ width: 220 }}
            value={type || undefined}
            options={TYPE_OPTIONS}
            onChange={(v) => setType(v ?? '')}
          />
        )}
        emptyDescription="暂无发送渠道"
        createLabel={canCreate ? '新建渠道' : undefined}
        onCreate={canCreate ? openCreate : undefined}
      />
      <Text type="secondary" style={{ fontSize: 12 }}>密钥只写不读：编辑时留空表示保留原密钥</Text>

      <Modal
        title={editing ? '编辑发送渠道' : '新建发送渠道'}
        open={open}
        onCancel={() => setOpen(false)}
        onOk={handleSave}
        okText="保存"
        confirmLoading={isSubmitting}
        destroyOnHidden
      >
        <Form form={form} layout="vertical" preserve={false}>
          <Form.Item
            name="code"
            label="编码"
            extra="发送消息时 channel 字段填这个编码"
            rules={[
              { required: true, message: '请输入编码' },
              { pattern: /^[A-Za-z0-9._-]{1,64}$/, message: '仅允许字母、数字、点、下划线、短横线' },
            ]}
          >
            <Input placeholder="例如 feishu" />
          </Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true, message: '请输入名称' }]}>
            <Input placeholder="例如 飞书研发群" />
          </Form.Item>
          <Form.Item name="type" label="类型" rules={[{ required: true, message: '请选择类型' }]}>
            <Select options={TYPE_OPTIONS} />
          </Form.Item>
          <Form.Item
            name="webhookUrl"
            label="投递地址"
            extra="飞书群机器人地址（open.feishu.cn/.../hook/...）或你自己的 webhook 地址"
            rules={watchType === 'webhook' || watchType === 'feishu' ? [{ required: true, message: '请输入投递地址' }] : []}
          >
            <Input placeholder="https://open.feishu.cn/open-apis/bot/v2/hook/..." />
          </Form.Item>
          <Form.Item
            name="secret"
            label="签名密钥"
            extra={editing?.secretConfigured ? '已配置，留空表示不修改' : '飞书机器人可选：开启签名校验时填写'}
          >
            <Input.Password autoComplete="new-password" placeholder={editing?.secretConfigured ? '已配置' : '未配置'} />
          </Form.Item>
          <Form.Item name="enabled" label="启用" valuePropName="checked">
            <Switch />
          </Form.Item>
          <Form.Item name="remark" label="备注">
            <Input />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
}
