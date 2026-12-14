/**
 * 流水线编辑抽屉：M0 只覆盖构建/运行所需的基础配置。
 * code 创建后不可改；webhook_secret 留空表示保留原密钥。
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  App, AutoComplete, Button, Drawer, Form, Input, InputNumber, Select, Space, Spin, Switch,
} from 'antd';
import { useMutation } from '@tanstack/react-query';
import { releaseApi, dictApi } from '@/cd/api/cd';
import type { GitBranch, GitRepo, Pipeline, PipelineInput } from '@/cd/types/cd';

interface Props {
  open: boolean;
  initial: Pipeline | null;
  onClose: () => void;
  onSaved: () => void;
}

const fallbackLayouts = [
  { value: 'monorepo', label: '单仓多服务' },
  { value: 'polyrepo', label: '单仓单服务' },
];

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
  notifyOnSuccess: false,
  manifest: '',
  layout: 'polyrepo',
  webhookSecret: '',
};

export default function PipelineFormDrawer({ open, initial, onClose, onSaved }: Props) {
  const { message } = App.useApp();
  const [form] = Form.useForm<PipelineInput>();
  const [repoOptions, setRepoOptions] = useState<GitRepo[]>([]);
  const [repoLoading, setRepoLoading] = useState(false);
  const [repoLoaded, setRepoLoaded] = useState(false);
  const [repoMessage, setRepoMessage] = useState('');
  const [repoHasMore, setRepoHasMore] = useState(false);
  const [branchOptions, setBranchOptions] = useState<GitBranch[]>([]);
  const [branchLoading, setBranchLoading] = useState(false);
  const [branchMessage, setBranchMessage] = useState('');
  // 仓库形态选项来自字典 repo_layout；取不到时给一份兜底，避免下拉空白挡住提交。
  const [layoutOptions, setLayoutOptions] = useState<{ value: string; label: string }[]>(fallbackLayouts);
  const [layoutLoading, setLayoutLoading] = useState(false);
  const layoutLoaded = useRef(false);
  const repoSeq = useRef(0);
  const branchSeq = useRef(0);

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
      notifyOnSuccess: !!initial.notifyOnSuccess,
      manifest: initial.manifest || '',
      webhookSecret: '',
    } : defaults);
    form.resetFields();
    if (initial) {
      // 老流水线 layout 为空，按服务清单是否配置兜底，与后端推断口径一致。
      const layout = initial.layout || (initial.manifest ? 'monorepo' : 'polyrepo');
      form.setFieldsValue({ ...initial, layout, webhookSecret: '' });
    }
    setRepoOptions([]);
    setRepoLoading(false);
    setRepoLoaded(false);
    setRepoMessage('');
    setRepoHasMore(false);
    setBranchOptions([]);
    setBranchLoading(false);
    setBranchMessage('');
  }, [open, initial, form]);

  // 仓库形态是字典项，打开抽屉时拉一次；失败就保持兜底文案。
  useEffect(() => {
    if (!open || layoutLoaded.current) return;
    layoutLoaded.current = true;
    setLayoutLoading(true);
    dictApi.items('repo_layout')
      .then((items) => {
        const opts = items.map((i) => ({ value: i.value, label: i.label }));
        if (opts.length > 0) setLayoutOptions(opts);
      })
      .catch(() => { layoutLoaded.current = false; })
      .finally(() => setLayoutLoading(false));
  }, [open]);

  const loadRepos = async () => {
    if (repoLoaded || repoLoading) return;
    const seq = ++repoSeq.current;
    setRepoLoading(true);
    setRepoMessage('');
    try {
      const res = await releaseApi.gitRepos('', 500);
      if (seq !== repoSeq.current) return;
      setRepoOptions(res.items ?? []);
      setRepoHasMore(!!res.hasMore);
      setRepoMessage(res.message ?? '');
      setRepoLoaded(true);
    } catch (e) {
      if (seq !== repoSeq.current) return;
      setRepoMessage(e instanceof Error ? e.message : '仓库列表查询失败');
      setRepoLoaded(true);
    } finally {
      if (seq === repoSeq.current) setRepoLoading(false);
    }
  };

  const loadBranches = async (repo: string) => {
    const repository = repo.trim();
    if (!repository) {
      setBranchOptions([]);
      setBranchMessage('');
      return;
    }
    const seq = ++branchSeq.current;
    setBranchLoading(true);
    setBranchMessage('');
    try {
      const res = await releaseApi.gitBranches(repository, '', 500);
      if (seq !== branchSeq.current) return;
      setBranchOptions(res.items ?? []);
      setBranchMessage(res.message ?? '');
    } catch (e) {
      if (seq !== branchSeq.current) return;
      setBranchOptions([]);
      setBranchMessage(e instanceof Error ? e.message : '分支查询失败，可直接输入分支名');
    } finally {
      if (seq === branchSeq.current) setBranchLoading(false);
    }
  };

  const repoSelectOptions = useMemo(() => repoOptions.map((r) => ({
    value: r.cloneUrl,
    label: `${r.fullName}${r.private ? ' · 私有' : ''}${r.defaultBranch ? ` · ${r.defaultBranch}` : ''}`,
  })), [repoOptions]);

  const branchSelectOptions = useMemo(() => branchOptions.map((b) => ({
    value: b.name,
    label: `${b.name}${b.isDefault ? ' · 默认' : ''}${b.protected ? ' · 保护' : ''}`,
  })), [branchOptions]);

  const repoHint = repoMessage
    || (repoHasMore ? '仓库较多，仅返回最近更新的一批；可直接粘贴仓库地址' : '')
    || '可选择当前 Git 连接可见的仓库，也可直接粘贴地址';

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
          label="Git 仓库"
          extra={repoHint}
          rules={[{ required: true, message: '请选择或输入 Git 仓库地址' }]}
        >
          <AutoComplete
            options={repoSelectOptions}
            onFocus={() => void loadRepos()}
            onSelect={(value: string) => {
              const repo = repoOptions.find((r) => r.cloneUrl === value);
              if (repo && !form.getFieldValue('branchFilter')) {
                form.setFieldsValue({ branchFilter: repo.defaultBranch });
              }
              void loadBranches(value);
            }}
            onChange={() => {
              setBranchOptions([]);
              setBranchMessage('');
            }}
            filterOption={(input, option) => {
              const key = input.toLowerCase();
              return String(option?.value ?? '').toLowerCase().includes(key)
                || String(option?.label ?? '').toLowerCase().includes(key);
            }}
            notFoundContent={repoLoading ? <Spin size="small" /> : (repoMessage || '未找到仓库，可直接粘贴 Git 地址')}
            placeholder="选择仓库或粘贴 https://git.example.com/group/repo.git"
          />
        </Form.Item>
        <Form.Item
          name="branchFilter"
          label="分支"
          extra="留空使用仓库默认分支；可选择、输入分支名，或填 main,dev / *"
        >
          <AutoComplete
            options={branchSelectOptions}
            onFocus={() => {
              const repo = String(form.getFieldValue('repoUrl') ?? '').trim();
              if (repo && branchOptions.length === 0 && !branchLoading) void loadBranches(repo);
            }}
            notFoundContent={
              branchLoading
                ? <Spin size="small" />
                : (branchMessage || (form.getFieldValue('repoUrl') ? '暂无分支，可直接输入分支名' : '请先选择仓库'))
            }
            placeholder="main（留空则使用默认分支）"
          />
        </Form.Item>
        <Form.Item
          name="layout"
          label="仓库形态"
          extra="取值来自字典 repo_layout：单仓多服务按服务清单+本次改动挑出要发的服务；单仓单服务一条流水线对应一个镜像"
        >
          <Select
            options={layoutOptions}
            placeholder="单仓单服务"
            loading={layoutLoading}
          />
        </Form.Item>
        <Form.Item noStyle shouldUpdate={(prev, cur) => prev.layout !== cur.layout}>
          {() => (form.getFieldValue('layout') === 'monorepo' ? (
            <Form.Item
              name="manifest"
              label="服务清单"
              rules={[{ required: true, message: '单仓多服务必须填服务清单' }]}
              extra="相对仓库根的服务清单（如 fastarch.yaml）：cd 读清单发现服务，按本次提交的改动只发布受影响的服务，版本与镜像 tag 由 cd 自动推导"
            >
              <Input placeholder="fastarch.yaml" />
            </Form.Item>
          ) : (
            <Form.Item name="manifest" label="服务清单" extra="单仓单服务不需要服务清单">
              <Input placeholder="—" disabled />
            </Form.Item>
          ))}
        </Form.Item>
        <Form.Item
          name="buildContext"
          label="服务目录"
          extra="相对仓库根，Dockerfile 放在该目录下；docker 构建上下文固定为仓库根（monorepo 要共享 idl/contrib）。填了服务清单时可留空（按仓库根处理）"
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
        <Form.Item
          name="notifyOnSuccess"
          label="成功也通知"
          valuePropName="checked"
          extra="打开后这条流水线发布成功也会推送通知（失败始终通知）；全局出口未配置时不发"
        >
          <Switch />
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
