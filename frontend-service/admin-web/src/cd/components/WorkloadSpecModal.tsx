/**
 * 工作负载期望状态编辑框：端口、副本数、探针路径、入口域名这些「通用配置」的入口。
 * 保存只写 cd 库（并立刻影响「期望 YAML」），不会直接 apply 集群：
 * 平台服务仍由 kubectl 落盘，流水线应用在下次发布时按新配置渲染。
 */
import { useEffect } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Form, Input, InputNumber, Modal, Space, Tag, Typography } from 'antd';
import { clusterApi } from '@/cd/api/cd';
import type { UpdateWorkloadSpecRequest } from '@/cd/types/cd';

const { Text } = Typography;

interface Props {
  open: boolean;
  cluster: string;
  namespace: string;
  name: string;
  kind?: string;
  onClose: () => void;
}

interface FormValues extends UpdateWorkloadSpecRequest {
  envJson?: string;
  resourcesJson?: string;
  labelsJson?: string;
}

const jsonRule = (label: string) => ({
  validator: async (_: unknown, value?: string) => {
    const raw = (value ?? '').trim();
    if (!raw) return;
    try {
      JSON.parse(raw);
    } catch {
      throw new Error(`${label} 不是合法 JSON`);
    }
  },
});

export default function WorkloadSpecModal({ open, cluster, namespace, name, kind, onClose }: Props) {
  const qc = useQueryClient();
  const { message } = App.useApp();
  const [form] = Form.useForm<FormValues>();

  const specQuery = useQuery({
    queryKey: ['cd', 'workload-spec', cluster, namespace, name, kind],
    queryFn: () => clusterApi.workloadSpec(cluster, namespace, name, kind),
    enabled: open && Boolean(cluster && namespace && name),
  });
  const spec = specQuery.data;

  useEffect(() => {
    if (!open || !spec) return;
    form.setFieldsValue({
      kind: spec.kind || 'deployment',
      image: spec.image,
      replicas: spec.replicas || 1,
      containerPort: spec.containerPort || 80,
      servicePort: spec.servicePort || 80,
      healthPath: spec.healthPath,
      ingressHost: spec.ingressHost,
      imagePullSecret: spec.imagePullSecret,
      envJson: spec.envJson,
      resourcesJson: spec.resourcesJson,
      labelsJson: spec.labelsJson,
    });
  }, [open, spec, form]);

  const saveMutation = useMutation({
    mutationFn: async (values: FormValues) =>
      clusterApi.updateWorkloadSpec(cluster, namespace, name, {
        kind: values.kind || 'deployment',
        image: values.image.trim(),
        replicas: values.replicas,
        containerPort: values.containerPort,
        servicePort: values.servicePort,
        healthPath: values.healthPath ?? '',
        ingressHost: values.ingressHost ?? '',
        imagePullSecret: values.imagePullSecret ?? '',
        envJson: values.envJson ?? '',
        resourcesJson: values.resourcesJson ?? '',
        labelsJson: values.labelsJson ?? '',
      }),
    onSuccess: async () => {
      message.success('期望状态已保存');
      await qc.invalidateQueries({ queryKey: ['cd', 'workload-manifest'] });
      await qc.invalidateQueries({ queryKey: ['cd', 'workload-spec'] });
      onClose();
    },
    onError: (e: Error) => message.error(e.message),
  });

  return (
    <Modal
      title={`编辑期望状态 · ${namespace} / ${name}`}
      open={open}
      onCancel={onClose}
      onOk={() => form.submit()}
      confirmLoading={saveMutation.isPending}
      width={760}
      destroyOnClose
      okText="保存"
    >
      <Space direction="vertical" style={{ width: '100%' }} size={12}>
        <Alert
          type="info"
          showIcon
          message={
            spec?.found ? (
              <>
                当前来源：
                <Tag color={spec.source === 'pipeline' ? 'green' : 'geekblue'}>
                  {spec.source === 'pipeline' ? '流水线发布（cd 负责 apply）' : '平台登记（kubectl apply）'}
                </Tag>
                保存后只更新 cd 里的登记与「期望 YAML」；平台服务需要自己 `kubectl apply` 落盘，
                流水线应用在下次发布时生效（副本数与环境变量、资源配额会被保留）。
              </>
            ) : (
              '这个工作负载还没有期望状态登记，保存后会新建一条（来源标记为 platform）。'
            )
          }
        />
        <Form form={form} layout="vertical" preserve={false} onFinish={(v) => saveMutation.mutate(v)}>
          <Form.Item label="镜像（含 tag）" name="image" rules={[{ required: true, message: '请输入镜像' }]}>
            <Input placeholder="例如：172.17.0.1:5000/fastarch/demo:sha-abc1234" />
          </Form.Item>
          <Space size={12} style={{ width: '100%' }} align="start">
            <Form.Item
              label="副本数"
              name="replicas"
              rules={[{ required: true, message: '请输入副本数' }]}
              style={{ width: 160 }}
            >
              <InputNumber min={1} max={200} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item
              label="容器端口"
              name="containerPort"
              rules={[{ required: true, message: '请输入容器端口' }]}
              style={{ width: 160 }}
            >
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item
              label="Service 端口"
              name="servicePort"
              rules={[{ required: true, message: '请输入 Service 端口' }]}
              style={{ width: 180 }}
            >
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
          </Space>
          <Form.Item label="健康检查路径" name="healthPath" extra="留空表示不配就绪探针">
            <Input placeholder="/healthz" />
          </Form.Item>
          <Form.Item label="入口域名" name="ingressHost" extra="只填主机名；留空表示不建 Ingress">
            <Input placeholder="demo.fastarch.local" />
          </Form.Item>
          <Form.Item label="镜像拉取 Secret" name="imagePullSecret" extra="私有仓库时需要，例如 harbor-pull">
            <Input placeholder="harbor-pull" />
          </Form.Item>
          <Form.Item label="环境变量（JSON）" name="envJson" rules={[jsonRule('环境变量')]}>
            <Input.TextArea rows={2} placeholder={'{"LOG_LEVEL":"info"}'} />
          </Form.Item>
          <Form.Item label="资源配额（JSON）" name="resourcesJson" rules={[jsonRule('资源配额')]}>
            <Input.TextArea rows={2} placeholder={'{"requests":{"cpu":"100m","memory":"128Mi"}}'} />
          </Form.Item>
          <Form.Item label="额外标签（JSON）" name="labelsJson" rules={[jsonRule('额外标签')]}>
            <Input.TextArea rows={2} placeholder={'{"team":"platform"}'} />
          </Form.Item>
          <Text type="secondary" style={{ fontSize: 12 }}>
            环境变量会与 APP_VERSION 一起注入容器；资源配额按 requests/limits 渲染；额外标签并进对象与 Pod 标签。
          </Text>
        </Form>
      </Space>
    </Modal>
  );
}
