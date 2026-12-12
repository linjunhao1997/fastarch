import { useMemo } from 'react';
import { Button, Flex, Popover, Tag, message } from 'antd';
import { useNavigate, useSearchParams } from 'react-router';
import { roleApi } from '@/iam/api/iam';
import { ListPageShell } from '@/shared/components/ListPageShell';
import { StatusTag } from '@/shared/components/StatusTag';
import { useConfirmDelete } from '@/shared/components/ConfirmDelete';
import { useApiErrorNotification } from '@/shared/hooks/useApiError';
import { usePermissions } from '@/shared/hooks/permission-context';
import { useTableQuery } from '@/shared/hooks/useTableQuery';
import type { Role } from '@/iam/types';
import { ACTIONS, buildSuccessMessage } from '@/shared/types/copywriting';
import { PERMISSIONS } from '@/shared/types/permissions';
import { formatDateTime } from '@/shared/utils/datetime';

export default function RoleManagementPage() {
  const navigate = useNavigate();
  const showNotification = useApiErrorNotification();
  const confirmDelete = useConfirmDelete();
  const { hasPermission } = usePermissions();
  const [searchParams] = useSearchParams();
  const tableQuery = useTableQuery({
    domain: 'roles',
    fetcher: (currentPage, pageSize, keyword) => roleApi.list(currentPage, pageSize, keyword),
    getItems: (response) => response.roles,
  });
  const canCreate = hasPermission(PERMISSIONS.roleCreate);
  const canUpdate = hasPermission(PERMISSIONS.roleUpdate);
  const canDelete = hasPermission(PERMISSIONS.roleDelete);

  const columns = useMemo(() => [
    { title: 'ID', dataIndex: 'id', key: 'id' },
    { title: '角色名称', dataIndex: 'name', key: 'name' },
    { title: '角色编码', dataIndex: 'roleCode', key: 'roleCode' },
    {
      title: '所属应用',
      dataIndex: 'application',
      key: 'application',
      render: (app: Role['application']) =>
        app ? `${app.name}（${app.code}）` : '—',
    },
    {
      title: '状态',
      dataIndex: 'enabledStatus',
      key: 'enabledStatus',
      render: (status: string) => <StatusTag status={status} />,
    },
    {
      title: '权限编码',
      dataIndex: 'permissionCodeList',
      key: 'permissionCodeList',
      width: 300,
      // 超管那种几十个码的角色若全量平铺，单个 tag 就是一行，能把表格行撑到整屏
      // （实测行高 ~600px、页面滚动 2000px+）。列表只露前 3 个，其余进气泡看全量。
      render: (permissionCodeList: string[] | undefined) => {
        if (!permissionCodeList || permissionCodeList.length === 0) return '—';
        const shown = permissionCodeList.slice(0, 3);
        const rest = permissionCodeList.length - shown.length;
        return (
          <Flex gap={4} wrap align="center">
            {shown.map((code) => <Tag key={code} style={{ marginInlineEnd: 0 }}>{code}</Tag>)}
            {rest > 0 ? (
              <Popover
                trigger="click"
                placement="bottomLeft"
                title={`全部 ${permissionCodeList.length} 个权限码`}
                content={(
                  <div style={{ maxWidth: 420, maxHeight: 320, overflow: 'auto', display: 'flex', flexWrap: 'wrap', gap: 4 }}>
                    {permissionCodeList.map((code) => <Tag key={code} style={{ marginInlineEnd: 0 }}>{code}</Tag>)}
                  </div>
                )}
              >
                <Button type="link" size="small" style={{ padding: 0 }}>{`+${rest}`}</Button>
              </Popover>
            ) : null}
          </Flex>
        );
      },
    },
    { title: '创建人', dataIndex: 'createdBy', key: 'createdBy' },
    { title: '创建时间', dataIndex: 'createTime', key: 'createTime', render: formatDateTime },
    { title: '修改人', dataIndex: 'updatedBy', key: 'updatedBy' },
    { title: '修改时间', dataIndex: 'updateTime', key: 'updateTime', render: formatDateTime },
    {
      title: '操作',
      fixed: 'right' as const,
      key: 'action',
      render: (_: unknown, record: Role) => (
        <Flex gap={0}>
          {canUpdate ? (
            <Button type="link" onClick={() => navigate(`/authorization_management/role_edit/${record.id}`)}>
              {ACTIONS.edit}
            </Button>
          ) : null}
          {canDelete ? (
            <Button
              type="link"
              danger
              onClick={() => confirmDelete({
                entityType: '角色',
                entityName: record.name,
                onDelete: async () => {
                  await roleApi.delete(record.id);
                  await tableQuery.refresh();
                  message.success(buildSuccessMessage(ACTIONS.delete));
                },
                onError: (error) => showNotification(error, '删除角色失败'),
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
    <ListPageShell<Role>
      columns={columns}
      tableQuery={tableQuery}
      searchPlaceholder="搜索角色名称或编码"
      keyword={searchParams.get('keyword') ?? ''}
      onSearch={tableQuery.setKeyword}
      emptyDescription="暂无角色"
      createLabel={canCreate ? `${ACTIONS.create}角色` : undefined}
      onCreate={canCreate ? () => navigate('/authorization_management/role_create') : undefined}
    />
  );
}
