import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Divider, Modal, Select, Tag, Flex } from 'antd';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { useSubmitLock } from '@/shared/hooks/useSubmitLock';
import type { Account } from '@/iam/types';
import { ACTIONS } from '@/shared/types/copywriting';
import { accountApi, applicationApi, namespaceApi } from '@/iam/api/iam';

interface AdmittedApplicationsModalProps {
  open: boolean;
  account: Account | null;
  onClose: () => void;
  onSuccess: () => void;
}

/**
 * 设置用户的接入维度（ADR-0008 / ADR-0010）：
 * - 接入应用（applicationIds，全量覆盖）：仅功能配置维度（角色归属/菜单准入）；
 * - 数据命名空间（namespace_ids，全量覆盖）：数据隔离维度，对应 UpdateAccountNamespaces。
 * 两者正交，分别提交到独立的 PATCH 接口。
 */
export function AdmittedApplicationsModal({ open, account, onClose, onSuccess }: AdmittedApplicationsModalProps) {
  const [admittedIds, setAdmittedIds] = useState<string[]>([]);
  const [namespaceIds, setNamespaceIds] = useState<string[]>([]);
  const showNotification = useApiErrorNotification();
  const { isSubmitting, run } = useSubmitLock();

  const applicationsQuery = useQuery({
    queryKey: ['iam', 'application-options'],
    queryFn: () => applicationApi.list(1, 100),
    enabled: open,
    staleTime: 0,
  });
  const namespacesQuery = useQuery({
    queryKey: ['iam', 'namespace-options'],
    queryFn: () => namespaceApi.list(1, 100),
    enabled: open,
    staleTime: 0,
  });
  const applications = applicationsQuery.data?.applications ?? [];
  const namespaces = namespacesQuery.data?.namespaces ?? [];

  useEffect(() => {
    if (!open || !account) return;
    setAdmittedIds((account.applications ?? []).map((app) => app.id));
    setNamespaceIds((account.namespaces ?? []).map((space) => space.id));
  }, [account, open]);

  useEffect(() => {
    if (applicationsQuery.isError) {
      showNotification(applicationsQuery.error, '获取应用列表失败');
    }
    if (namespacesQuery.isError) {
      showNotification(namespacesQuery.error, '获取命名空间列表失败');
    }
  }, [
    applicationsQuery.error,
    applicationsQuery.isError,
    namespacesQuery.error,
    namespacesQuery.isError,
    showNotification,
  ]);

  const handleSubmit = () => {
    if (!account) return;
    run(async () => {
      await accountApi.updateApplications(account.id, admittedIds);
      await accountApi.updateNamespaces(account.id, namespaceIds);
      onSuccess();
      onClose();
    }).catch((error) => showNotification(error, '分配失败'));
  };

  const enabledApps = applications.filter((app) => app.status === 'enabled');
  const admittedOptions = enabledApps.map((app) => ({ value: app.id, label: `${app.name}（${app.code}）` }));
  const appNameOf = (id: string) => applications.find((app) => app.id === id)?.name ?? id;
  const enabledNamespaces = namespaces.filter((space) => space.status === 'enabled');
  const namespaceOptions = enabledNamespaces.map((space) => ({
    value: space.id,
    label: `${space.name}（${space.code}）`,
  }));
  const namespaceNameOf = (id: string) => namespaces.find((space) => space.id === id)?.name ?? id;
  const listLoading = applicationsQuery.isLoading || namespacesQuery.isLoading;

  return (
    <Modal
      title={`设置接入维度：${account?.username ?? ''}`}
      open={open}
      onCancel={onClose}
      onOk={handleSubmit}
      confirmLoading={isSubmitting}
      okButtonProps={{ disabled: listLoading }}
      okText={ACTIONS.confirm}
      cancelText={ACTIONS.cancel}
    >
      <Flex vertical gap={12}>
        <div>
          <div style={{ marginBottom: 4 }}>接入应用（功能配置：角色归属/菜单准入；可多选）</div>
          <Select
            mode="multiple"
            placeholder="选择该用户可接入的应用"
            loading={applicationsQuery.isLoading}
            value={admittedIds}
            onChange={setAdmittedIds}
            optionFilterProp="label"
            options={admittedOptions}
            style={{ width: '100%' }}
          />
          <Flex gap={4} wrap style={{ marginTop: 8 }}>
            {admittedIds.length > 0
              ? admittedIds.map((id) => <Tag key={id} color="geekblue">{appNameOf(id)}</Tag>)
              : <Tag>未接入任何应用（该用户将无法进入控制台）</Tag>}
          </Flex>
        </div>
        <Divider style={{ margin: 0 }} />
        <div>
          <div style={{ marginBottom: 4 }}>数据命名空间（ADR-0010 数据范围；可多选）</div>
          <Select
            mode="multiple"
            placeholder="选择该用户可访问的数据命名空间"
            loading={namespacesQuery.isLoading}
            value={namespaceIds}
            onChange={setNamespaceIds}
            optionFilterProp="label"
            options={namespaceOptions}
            style={{ width: '100%' }}
            allowClear
          />
          <Flex gap={4} wrap style={{ marginTop: 8 }}>
            {namespaceIds.length > 0
              ? namespaceIds.map((id) => <Tag key={id} color="green">{namespaceNameOf(id)}</Tag>)
              : <Tag>未绑定数据命名空间（该用户将无法选择数据范围）</Tag>}
          </Flex>
        </div>
      </Flex>
    </Modal>
  );
}
