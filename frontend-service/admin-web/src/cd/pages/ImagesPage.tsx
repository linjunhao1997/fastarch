/**
 * 镜像管控面：宿主 Docker 镜像列表、删除与「本地目录构建镜像」。
 * 构建走 /cd/images/build 的服务端流，日志在抽屉里实时滚动；构建上下文目录必须
 * 位于服务端 work_dir 内（服务端会做越界校验）。
 */
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { containerApi } from '@/cd/api/cd';
import type { BuildImageRequest, Image } from '@/cd/types/cd';
import StreamLogDrawer from '@/cd/components/StreamLogDrawer';
import { PERMISSIONS } from '@/shared/types/permissions';
import { usePermissions } from '@/shared/hooks/permission-context';

const { Text } = Typography;

const formatSize = (size: string) => {
  const n = Number(size);
  if (!Number.isFinite(n) || n <= 0) return '-';
  const gb = n / 1024 / 1024 / 1024;
  if (gb >= 1) return `${gb.toFixed(2)} GiB`;
  return `${(n / 1024 / 1024).toFixed(1)} MiB`;
};

const parsePairs = (raw: string): Record<string, string> => {
  const out: Record<string, string> = {};
  raw
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
    .forEach((line) => {
      const idx = line.indexOf('=');
      if (idx <= 0) return;
      out[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
    });
  return out;
};

interface BuildFormValues {
  contextDir: string;
  image: string;
  version?: string;
  dockerfile?: string;
  buildArgsText?: string;
}

export default function ImagesPage() {
  const qc = useQueryClient();
  const { message } = App.useApp();
  const { hasPermission } = usePermissions();
  const [danglingOnly, setDanglingOnly] = useState(false);
  const [keyword, setKeyword] = useState('');
  const [buildOpen, setBuildOpen] = useState(false);
  const [buildBody, setBuildBody] = useState<BuildImageRequest | null>(null);
  const [form] = Form.useForm<BuildFormValues>();

  const imagesQuery = useQuery({
    queryKey: ['cd', 'images', danglingOnly, keyword],
    queryFn: () => containerApi.images(danglingOnly, keyword),
    refetchInterval: 30000,
  });

  const remove = useMutation({
    mutationFn: ({ id, force }: { id: string; force: boolean }) => containerApi.removeImage(id, force),
    onSuccess: async () => {
      message.success('镜像已删除');
      await qc.invalidateQueries({ queryKey: ['cd', 'images'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const submitBuild = async () => {
    const values = await form.validateFields();
    setBuildBody({
      contextDir: values.contextDir.trim(),
      image: values.image.trim(),
      version: values.version?.trim() || '',
      dockerfile: values.dockerfile?.trim() || '',
      buildArgs: parsePairs(values.buildArgsText ?? ''),
    });
    setBuildOpen(false);
    form.resetFields();
  };

  const columns: TableColumnsType<Image> = [
    {
      title: '标签',
      key: 'tags',
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          {(record.repoTags ?? []).length === 0 ? (
            <Tag color="default">dangling</Tag>
          ) : (
            (record.repoTags ?? []).map((t) => <Text key={t} style={{ fontSize: 12 }}>{t}</Text>)
          )}
          <Text type="secondary" style={{ fontSize: 11 }}>{record.id?.slice(0, 19)}</Text>
        </Space>
      ),
    },
    { title: '大小', dataIndex: 'size', key: 'size', width: 120, render: (v: string) => formatSize(v) },
    { title: '创建', dataIndex: 'created', key: 'created', width: 170 },
    {
      title: '操作',
      key: 'actions',
      fixed: 'right',
      width: 120,
      render: (_, record) =>
        hasPermission(PERMISSIONS.cdImageRemove) ? (
          <Popconfirm
            title="删除镜像"
            description="将强制删除该镜像，确认？"
            onConfirm={() => remove.mutate({ id: record.id, force: true })}
          >
            <Button size="small" type="link" danger>
              删除
            </Button>
          </Popconfirm>
        ) : null,
    },
  ];

  return (
    <Space direction="vertical" style={{ width: '100%' }} size={16}>
      <Card
        size="small"
        title="镜像"
        extra={
          <Flex gap={12} align="center" wrap>
            <Text type="secondary">只看悬空镜像</Text>
            <Switch checked={danglingOnly} onChange={setDanglingOnly} size="small" />
            <Input.Search
              allowClear
              placeholder="按标签过滤"
              style={{ width: 220 }}
              onSearch={setKeyword}
            />
            {hasPermission(PERMISSIONS.cdImageBuild) ? (
              <Button type="primary" onClick={() => setBuildOpen(true)}>
                构建镜像
              </Button>
            ) : null}
            <Button
              onClick={() => qc.invalidateQueries({ queryKey: ['cd', 'images'] })}
              loading={imagesQuery.isFetching}
            >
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
          dataSource={imagesQuery.data?.items ?? []}
          loading={imagesQuery.isLoading}
          pagination={{ pageSize: 12, showSizeChanger: false }}
        />
      </Card>

      <Modal
        title="构建镜像"
        open={buildOpen}
        onCancel={() => setBuildOpen(false)}
        onOk={submitBuild}
        okText="开始构建"
        width={680}
        destroyOnClose
      >
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 16 }}
          message="构建上下文目录必须位于服务端 work_dir 内（相对路径按 work_dir 解析），构建过程会流式输出日志。"
        />
        <Form form={form} layout="vertical" preserve={false}>
          <Form.Item
            label="构建上下文目录"
            name="contextDir"
            rules={[{ required: true, message: '请输入构建上下文目录' }]}
          >
            <Input placeholder="例如：deploy/demo 或 D:\\fastarch\\demo" />
          </Form.Item>
          <Form.Item
            label="镜像名"
            name="image"
            rules={[{ required: true, message: '请输入镜像名' }]}
          >
            <Input placeholder="例如：fastarch/demo" />
          </Form.Item>
          <Form.Item label="版本标签" name="version">
            <Input placeholder="例如：v1 或 20261205，留空则用 latest" />
          </Form.Item>
          <Form.Item label="Dockerfile" name="dockerfile">
            <Input placeholder="默认 Dockerfile；可指定相对路径，如 deploy/Dockerfile" />
          </Form.Item>
          <Form.Item label="构建参数（每行 key=value）" name="buildArgsText">
            <Input.TextArea rows={3} placeholder={'HTTP_PROXY=http://127.0.0.1:7890\nNODE_ENV=production'} />
          </Form.Item>
        </Form>
      </Modal>

      <StreamLogDrawer
        title={`镜像构建日志 · ${buildBody?.image ?? ''}`}
        open={Boolean(buildBody)}
        onClose={() => {
          setBuildBody(null);
          qc.invalidateQueries({ queryKey: ['cd', 'images'] });
        }}
        hint="构建完成后流会自动结束；关闭抽屉会中断构建日志读取（构建本身由 Docker 继续执行）。"
        start={(onLine) => {
          const body = buildBody;
          if (!body) return { abort: () => {}, done: Promise.resolve() };
          return containerApi.build(body, (l) => onLine(l.line));
        }}
      />
    </Space>
  );
}
