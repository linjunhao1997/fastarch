import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Form, Input, Button, Radio, Card, message, Select } from 'antd';
import { useNavigate } from 'react-router-dom';
import { accountApi, applicationApi, namespaceApi } from "@/iam/api/iam";
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { useSubmitLock } from '@/shared/hooks/useSubmitLock';
import { ACTIONS } from '@/shared/types/copywriting';

export default function CreateAccountPage() {
  const [form] = Form.useForm();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const showNotification = useApiErrorNotification();
  const { isSubmitting, run } = useSubmitLock();

  const { data: appsData, isLoading: appsLoading } = useQuery({
    queryKey: ['applications', 'create-account-options'],
    queryFn: () => applicationApi.list(1, 100),
  });
  // ADR-0010：数据命名空间是数据隔离维度，与接入应用（功能配置）分列展示。
  const { data: namespacesData, isLoading: namespacesLoading } = useQuery({
    queryKey: ['namespaces', 'create-account-options'],
    queryFn: () => namespaceApi.list(1, 100),
  });

  const enabledApps = (appsData?.applications ?? []).filter((app) => app.status === 'enabled');
  const appOptions = enabledApps.map((app) => ({ value: app.id, label: `${app.name}（${app.code}）` }));
  const enabledNamespaces = (namespacesData?.namespaces ?? []).filter((space) => space.status === 'enabled');
  const namespaceOptions = enabledNamespaces.map((space) => ({
    value: space.id,
    label: `${space.name}（${space.code}）`,
  }));

  const onFinish = async (values: {
    username: string;
    nickname?: string;
    email?: string;
    password: string;
    status: string;
    applicationIds: string[];
    namespaceIds?: string[];
  }) => {
    run(async () => {
      // 初始密码必填（后端 bcrypt 摘要落库）；email 可空，留空即不设置。
      // namespace 绑定通过独立的 UpdateAccountNamespaces 接口设置（创建请求体不含该字段）。
      const created = await accountApi.create({
        username: values.username,
        nickname: values.nickname,
        email: values.email,
        password: values.password,
        status: values.status,
        applicationIds: values.applicationIds,
      });
      if (values.namespaceIds?.length) {
        await accountApi.updateNamespaces(created.id, values.namespaceIds);
      }
      message.success(`${ACTIONS.create}成功`);
      queryClient.invalidateQueries({ queryKey: ['accounts'] });
      navigate('/account_management/account_list');
    }).catch((error) => showNotification(error, "用户创建失败"));
  };

  return (
    <div>
      <Card title="创建用户">
        <Form
          form={form}
          layout="vertical"
          initialValues={{ status: "enabled" }}
          onFinish={onFinish}
        >
          <Form.Item
            label="用户名"
            name="username"
            rules={[{ required: true, message: "请输入用户名!" }]}
          >
            <Input placeholder="唯一登录名" />
          </Form.Item>

          <Form.Item label="昵称" name="nickname">
            <Input placeholder="显示名（可留空）" />
          </Form.Item>

          <Form.Item
            label="邮箱"
            name="email"
            rules={[{ type: "email", message: "请输入有效的邮箱格式!" }]}
          >
            <Input placeholder="可留空；设置后可用邮箱登录" />
          </Form.Item>

          <Form.Item
            label="初始密码"
            name="password"
            rules={[
              { required: true, message: "请输入初始密码" },
              { min: 8, message: "密码至少 8 位" },
            ]}
          >
            <Input.Password placeholder="至少 8 位" />
          </Form.Item>

          <Form.Item
            label="接入应用（功能配置）"
            name="applicationIds"
            rules={[{ required: true, type: 'array', min: 1, message: "请至少选择一个接入应用" }]}
            extra="接入应用决定角色归属/菜单准入（功能配置维度），不决定数据范围；可多选、至少一项"
          >
            <Select
              mode="multiple"
              placeholder="选择接入应用（至少一项）"
              loading={appsLoading}
              options={appOptions}
              optionFilterProp="label"
            />
          </Form.Item>

          <Form.Item
            label="数据命名空间（数据范围）"
            name="namespaceIds"
            extra="ADR-0010：数据命名空间决定该用户可访问的数据范围，与接入应用正交；可留空，后续在分配弹窗中调整"
          >
            <Select
              mode="multiple"
              placeholder="选择数据命名空间（可选）"
              loading={namespacesLoading}
              options={namespaceOptions}
              optionFilterProp="label"
              allowClear
            />
          </Form.Item>

          <Form.Item label="状态" name="status" rules={[{ required: true, message: "请选择状态" }]}>
            <Radio.Group>
              <Radio value="enabled">启用</Radio>
              <Radio value="disabled">禁用</Radio>
            </Radio.Group>
          </Form.Item>

          <Form.Item>
            <Button type="primary" htmlType="submit" loading={isSubmitting}>
              {ACTIONS.create}
            </Button>
            <Button style={{ marginLeft: 8 }} onClick={() => navigate('/account_management/account_list')}>
              {ACTIONS.cancel}
            </Button>
          </Form.Item>
        </Form>
      </Card>
    </div>
  );
}
