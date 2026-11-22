import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Modal, Select, Flex } from 'antd';
import { EmptyState } from '@/shared/components/states';
import { accountApi, roleApi } from '@/iam/api/iam';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { useSubmitLock } from '@/shared/hooks/useSubmitLock';
import type { Account } from '@/iam/types';
import { ACTIONS } from '@/shared/types/copywriting';

interface BindRolesModalProps {
  open: boolean;
  account: Account | null;
  onClose: () => void;
  onSuccess: () => void;
}

export function BindRolesModal({ open, account, onClose, onSuccess }: BindRolesModalProps) {
  const [selectedRoleIds, setSelectedRoleIds] = useState<string[]>([]);
  const showNotification = useApiErrorNotification();
  const { isSubmitting, run } = useSubmitLock();

  // 初值与提交均按 roleId（ADR-0009）：账号详情的 roleIds 已由服务端按数据范围
  // 过滤，sender 侧看不到 iam 角色；跨应用同名码不再参与绑定，杜绝裸码越权删除。
  const initialRoleIds = account?.roleIds ?? [];

  const rolesQuery = useQuery({
    queryKey: ['iam', 'role-options'],
    queryFn: () => roleApi.list(1, 100),
    enabled: open,
    staleTime: 0,
  });
  const roles = rolesQuery.data?.roles ?? [];

  useEffect(() => {
    if (open) setSelectedRoleIds(account?.roleIds ?? []);
  }, [account, open]);

  useEffect(() => {
    if (rolesQuery.isError) {
      showNotification(rolesQuery.error, '获取角色列表失败');
    }
  }, [rolesQuery.error, rolesQuery.isError, showNotification]);

  const handleSubmit = () => {
    if (!account) return;
    run(async () => {
      const selected = new Set(selectedRoleIds);
      const initial = new Set(initialRoleIds);
      const addedRoleIds = [...selected].filter((id) => !initial.has(id));
      const removedRoleIds = [...initial].filter((id) => !selected.has(id));
      await accountApi.updateRoles(account.id, { addedRoleIds, removedRoleIds });
      onSuccess();
      onClose();
    });
  };

  return (
    <Modal
      title="绑定角色"
      open={open}
      onCancel={onClose}
      onOk={handleSubmit}
      confirmLoading={isSubmitting}
      okText={ACTIONS.save}
      cancelText={ACTIONS.cancel}
      destroyOnHidden
      width={500}
    >
      {roles.length === 0 && !rolesQuery.isLoading ? (
        <EmptyState description="暂无可绑定角色" action={{ text: '先去创建', onClick: onClose }} />
      ) : (
        <Flex vertical gap={8}>
          <div style={{ color: 'rgba(0,0,0,0.45)', fontSize: 12 }}>选择角色（{selectedRoleIds.length} 个已选）</div>
          <Select
            mode="multiple"
            style={{ width: '100%' }}
            loading={rolesQuery.isLoading}
            value={selectedRoleIds}
            onChange={setSelectedRoleIds}
            options={roles.map((role) => ({
              label: role.application ? `${role.name}（${role.application.code}）` : role.name,
              value: role.id,
            }))}
            placeholder="请选择角色"
          />
        </Flex>
      )}
    </Modal>
  );
}

