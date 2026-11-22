import { useEffect, useState } from "react";
import { useQueryClient } from '@tanstack/react-query';
import { Button, Form, Input, Select, message } from "antd";
import { useNavigate, useParams } from "react-router";
import { permissionApi, roleApi } from "@/iam/api/iam";
import type { Permission } from '@/iam/types';
import { useApiErrorNotification } from "@/shared/hooks/useApiError";
import { useSubmitLock } from "@/shared/hooks/useSubmitLock";
import { ACTIONS } from "@/shared/types/copywriting";

export default function EditRolePage() {
  const navigate = useNavigate();
  const { id } = useParams<{ id: string }>();
  const [form] = Form.useForm();
  const queryClient = useQueryClient();
  const [loading, setLoading] = useState(true);
  const showNotification = useApiErrorNotification();
  const { isSubmitting, run } = useSubmitLock();
  const [version, setVersion] = useState<number>(0);
  const [currentPermissionCodes, setCurrentPermissionCodes] = useState<string[]>([]);
  const [permissionOptions, setPermissionOptions] = useState<{ label: string; value: string }[]>([]);
  const [allPermissions, setAllPermissions] = useState<Permission[]>([]);
  const [roleAppId, setRoleAppId] = useState<string>('');
  const [roleAppLabel, setRoleAppLabel] = useState<string>('');

  useEffect(() => {
    const fetchRole = async () => {
      if (!id) return;
      try {
        const response = await roleApi.get(id);
        form.setFieldsValue({
          name: response.name,
          enabledStatus: response.enabledStatus,
          permissionCodeList: response.permissionCodeList,
        });
        setVersion(response.version);
        setCurrentPermissionCodes(response.permissionCodeList || []);
        setRoleAppId(response.applicationId);
        setRoleAppLabel(response.application
          ? `${response.application.name}（${response.application.code}）`
          : response.applicationId);
      } catch (error) {
        showNotification(error, "获取角色信息失败");
      } finally {
        setLoading(false);
      }
    };
    fetchRole();
  }, [id, form, showNotification]);

  useEffect(() => {
    const fetchPermissions = async () => {
      try {
        const response = await permissionApi.list(1, 100);
        setAllPermissions(response.permissions || []);
      } catch (error) {
        showNotification(error, "获取权限列表失败");
      }
    };
    fetchPermissions();
  }, [showNotification]);

  // 权限候选只列角色所属应用的码：跨应用码不可挂到本角色（服务端同样强校验）
  useEffect(() => {
    if (!roleAppId) {
      setPermissionOptions([]);
      return;
    }
    setPermissionOptions(
      allPermissions
        .filter((permission) => permission.application?.id === roleAppId)
        .map((permission) => ({
          label: `${permission.name}（${permission.permissionCode}）`,
          value: permission.permissionCode,
        })),
    );
  }, [allPermissions, roleAppId]);

  const onFinish = async (values: { name: string; enabledStatus: string; permissionCodeList?: string[] }) => {
    if (!id) return;
    run(async () => {
      const selected = new Set(values.permissionCodeList || []);
      const previous = new Set(currentPermissionCodes);
      await roleApi.update(id, {
        ...values,
        addedPermissionCodeList: [...selected].filter(code => !previous.has(code)),
        removedPermissionCodeList: [...previous].filter(code => !selected.has(code)),
        version,
      });
      message.success(`${ACTIONS.save}成功`);
      queryClient.invalidateQueries({ queryKey: ['roles'] });
      navigate('/authorization_management/role_management');
    }).catch((error) => showNotification(error, "角色保存失败"));
  };

  return (
    <div>
      <h2>编辑角色</h2>
      <Form form={form} layout="vertical" onFinish={onFinish} initialValues={{ enabledStatus: "enabled" }}>
        <Form.Item label="角色名称" name="name" rules={[{ required: true, message: "请输入角色名称" }]}>
          <Input disabled={loading} />
        </Form.Item>

        <Form.Item
          label="所属应用"
          extra="角色归属在数据边界上创建时锁定，不可修改（ADR 0006）"
        >
          <span>{roleAppLabel || '—'}</span>
        </Form.Item>

        <Form.Item
          label="权限"
          name="permissionCodeList"
          initialValue={currentPermissionCodes}
          extra="角色拥有的权限码在此授予（含页面查看码与操作级码）；菜单可见性由前端按码门槛判定，无需绑定菜单"
        >
          <Select mode="multiple" options={permissionOptions} disabled={loading} />
        </Form.Item>
        <Form.Item label="状态" name="enabledStatus" rules={[{ required: true, message: "请选择状态" }]}>
          <Select
            disabled={loading}
            options={[
              { label: "启用", value: "enabled" },
              { label: "禁用", value: "disabled" },
            ]}
          />
        </Form.Item>

        <Form.Item>
          <Button type="primary" htmlType="submit" loading={isSubmitting} disabled={loading}>{ACTIONS.save}</Button>
          <Button style={{ marginLeft: 8 }} onClick={() => navigate('/authorization_management/role_management')}>{ACTIONS.cancel}</Button>
        </Form.Item>
      </Form>
    </div>
  );
}
