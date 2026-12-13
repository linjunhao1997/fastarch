import { useMemo } from 'react';
import { Button, Flex, message } from 'antd';
import { useNavigate, useSearchParams } from 'react-router';
import { permissionApi } from '@/iam/api/iam';
import { ListPageShell } from '@/shared/components/ListPageShell';
import { StatusTag } from '@/shared/components/StatusTag';
import { useConfirmDelete } from '@/shared/components/ConfirmDelete';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { usePermissions } from '@/shared/hooks/permission-context';
import { useTableQuery } from '@/shared/hooks/useTableQuery';
import type { Permission } from '@/iam/types';
import { ACTIONS, buildSuccessMessage } from '@/shared/types/copywriting';
import { PERMISSIONS } from '@/shared/types/permissions';
import { formatDateTime } from '@/shared/utils/datetime';

export default function PermissionListPage() {
  const navigate = useNavigate();
  const showNotification = useApiErrorNotification();
  const confirmDelete = useConfirmDelete();
  const { hasPermission } = usePermissions();
  const [searchParams] = useSearchParams();
  const tableQuery = useTableQuery({
    domain: 'permissions',
    fetcher: (currentPage, pageSize, keyword) => permissionApi.list(currentPage, pageSize, keyword),
    getItems: (response) => response.permissions,
  });
  const canCreate = hasPermission(PERMISSIONS.permissionCreate);
  const canUpdate = hasPermission(PERMISSIONS.permissionUpdate);
  const canDelete = hasPermission(PERMISSIONS.permissionDelete);

  const columns = useMemo(() => [
    { title: 'ID', dataIndex: 'id', key: 'id' },
    { title: '权限名称', dataIndex: 'name', key: 'name' },
    { title: '权限编码', dataIndex: 'permissionCode', key: 'permissionCode' },
    {
      title: '所属应用',
      dataIndex: 'application',
      key: 'application',
      render: (app: Permission['application']) =>
        app ? `${app.name}（${app.code}）` : '—',
    },
    {
      title: '状态',
      dataIndex: 'enabledStatus',
      key: 'enabledStatus',
      render: (status: string) => <StatusTag status={status} />,
    },
    // 审计字段在窄屏（<1200px）隐藏，优先保证权限编码/应用/状态可读。
    { title: '创建人', dataIndex: 'createdBy', key: 'createdBy', responsive: ['xl' as const] },
    { title: '创建时间', dataIndex: 'createTime', key: 'createTime', responsive: ['xl' as const], render: formatDateTime },
    { title: '修改人', dataIndex: 'updatedBy', key: 'updatedBy', responsive: ['xl' as const] },
    { title: '修改时间', dataIndex: 'updateTime', key: 'updateTime', responsive: ['xl' as const], render: formatDateTime },
    {
      title: '操作',
      fixed: 'right' as const,
      key: 'action',
      render: (_: unknown, record: Permission) => (
        <Flex gap={0}>
          {canUpdate ? (
            <Button type="link" onClick={() => navigate(`/authorization_management/permission_edit/${record.id}`)}>
              {ACTIONS.edit}
            </Button>
          ) : null}
          {canDelete ? (
            <Button
              type="link"
              danger
              onClick={() => confirmDelete({
                entityType: '权限',
                entityName: record.name,
                onDelete: async () => {
                  await permissionApi.delete(record.id);
                  await tableQuery.refresh();
                  message.success(buildSuccessMessage(ACTIONS.delete));
                },
                onError: (error) => showNotification(error, '删除权限失败'),
              })}
            >
              {ACTIONS.delete}
            </Button>
          ) : null}
        </Flex>
      ),
    },
  ], [navigate, showNotification, tableQuery, confirmDelete, canDelete, canUpdate]);

  return (
    <ListPageShell<Permission>
      columns={columns}
      tableQuery={tableQuery}
      searchPlaceholder="搜索权限名称或编码"
      keyword={searchParams.get('keyword') ?? ''}
      onSearch={tableQuery.setKeyword}
      emptyDescription="暂无权限"
      createLabel={canCreate ? `${ACTIONS.create}权限` : undefined}
      onCreate={canCreate ? () => navigate('/authorization_management/permission_create') : undefined}
    />
  );
}
