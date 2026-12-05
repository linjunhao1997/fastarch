/**
 * 流水线编辑抽屉：M0 只覆盖构建/运行所需的基础配置。
 * code 创建后不可改；webhook_secret 留空表示保留原密钥。
 */
import { useEffect } from 'react';
import { App, Button, Drawer, Form, Input, InputNumber, Select, Space, Switch } from 'antd';
import { useMutation } from '@tanstack/react-query';
import { releaseApi } from '@/cd/api/cd';
import type { Pipeline, PipelineInput } from '@/cd/types/cd';

interface Props {
  open: boolean;
  initial: Pipeline | null;
  onClose: () => void;
  onSaved: () => void;
}

const defaults: PipelineInput = {
  code: '',
  name: '',
  image: '',
  buildContext: '.',
  containerPort: 8080,
  healthPath: '/healthz',
  description: '',
  enabled: true,
  repoUrl: '',
  branchFilter: '',
  versionStrategy: 'commit',
  webhookEnvironment: 'dev',
  webhookSecret: '',
};

export default function PipelineFormDrawer({ open, initial, onClose, onSaved }: Props) {
  const { message } = App.useApp();
  const [form] = Form.useForm<PipelineInput>();

  useEffect(() => {
    if (!open) return;
    form.setFieldsValue(initial ? {
      code: initial.code,
      name: initial.name,
      image: initial.image,
      buildContext: initial.buildContext,
      containerPort: initial.containerPort,
      healthPath: initial.healthPath,
      description: initial.description,
      enabled: initial.enabled,
      repoUrl: initial.repoUrl,
      branchFilter: initial.branchFilter,
      versionStrategy: initial.versionStrategy || 'commit',
      webhookEnvironment: initial.webhookEnvironment || 'dev',
      webhookSecret: '',
    } : defaults);
    form.resetFields();
    if (initial) form.setFieldsValue({ ...initial, webhookSecret: '' });
  }, [open, initial, form]);

  const save = useMutation({
    mutationFn: (values: PipelineInput) =>
      initial ? releaseApi.updatePipeline(initial.code, values) : releaseApi.createPipeline(values),
    onSuccess: () => {
      message.success(initial ? '流水线已更新' : '流水线已创建');
      onSaved();
      onClose();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const submit = async () => {
    const values = await form.validateFields();
    save.mutate({ ...defaults, ...values, webhookSecret: values.webhookSecret?.trim() ?? '' });
  };

  return (
    <Drawer
      title={initial ? `编辑流水线 ${initial.code}` : '新建流水线'}
      width={520}
      open={open}
      onClose={onClose}
      destroyOnClose
      extra={(
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button type="primary" loading={save.isPending} onClick={() => void submit()}>
            保存
          </Button>
        </Space>
      )}
    >
      <Form form={form} layout="vertical" initialValues={defaults}>
        <Form.Item name="code" label="Code" rules={[
          { required: true, message: '请输入 code' },
          { pattern: /^[A-Za-z0-9._-]{1,64}$/, message: '仅允许字母、数字、点、下划线、短横线，1-64 位' },
        ]}>
          <Input disabled={!!initial} placeholder="例如 fastarch-api" />
        </Form.Item>
        <Form.Item name="name" label="名称" rules={[{ required: true, message: '请输入名称' }]}>
          <Input placeholder="流水线展示名" />
        </Form.Item>
        <Form.Item name="image" label="镜像" rules={[{ required: true, message: '请输入镜像名' }]}>
          <Input placeholder="例如 fastarch-api" />
        </Form.Item>
        <Form.Item
          name="repoUrl"
          label="Git 仓库地址"
          extra="每次运行前由平台 clone 到 work_dir/builds，构建该提交；支持 HTTPS/SSH"
          rules={[{ required: true, message: '请输入 Git 仓库地址' }]}
        >
          <Input placeholder="https://git.example.com/group/repo.git" />
        </Form.Item>
        <Form.Item name="branchFilter" label="分支过滤">
          <Input placeholder="main（留空则使用仓库默认分支；支持逗号与 *）" />
        </Form.Item>
        <Form.Item
          name="buildContext"
          label="构建上下文"
          extra="相对仓库根目录；Dockerfile 在仓库根目录时填 ."
          rules={[{ required: true, message: '请输入构建上下文' }]}
        >
          <Input placeholder="." />
        </Form.Item>
        <Space size="middle" style={{ width: '100%' }}>
          <Form.Item name="containerPort" label="容器端口" rules={[{ required: true, message: '请输入端口' }]}>
            <InputNumber min={1} max={65535} style={{ width: 160 }} />
          </Form.Item>
          <Form.Item name="healthPath" label="健康检查路径" style={{ flex: 1 }}>
            <Input placeholder="/healthz" />
          </Form.Item>
        </Space>
        <Form.Item name="versionStrategy" label="版本策略">
          <Select options={[
            { value: 'commit', label: 'commit（提交 SHA）' },
            { value: 'tag', label: 'tag（Git tag）' },
          ]} />
        </Form.Item>
        <Form.Item name="webhookEnvironment" label="Webhook 默认环境">
          <Input placeholder="dev" />
        </Form.Item>
        <Form.Item name="webhookSecret" label="Webhook 密钥" extra="至少 16 位；编辑时留空表示保留原密钥">
          <Input.Password autoComplete="new-password" placeholder={initial?.webhookConfigured ? '已配置，留空不修改' : '未配置'} />
        </Form.Item>
        <Form.Item name="description" label="描述">
          <Input.TextArea rows={3} />
        </Form.Item>
        <Form.Item name="enabled" label="启用" valuePropName="checked">
          <Switch />
        </Form.Item>
      </Form>
    </Drawer>
  );
}
