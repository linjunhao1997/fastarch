import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, App, Button, Drawer, Empty, Modal, Popconfirm, Space, Table, Tag, Typography } from 'antd';
import dayjs from 'dayjs';
import { ApiError } from '@/shared/api/request';
import { homeApi } from '@/home/api/home';
import HomepagePreview from '@/home/pages/HomepagePreview';
import {
  normalizeHomepageContent,
  toVersionNumber,
  type HomepageContent,
  type HomepageRecord,
  type HomepageRelease,
} from '@/home/types/homepage';

const { Text } = Typography;

interface HomepageReleaseDrawerProps {
  open: boolean;
  onClose: () => void;
  currentVersion: number;
  canRollback: boolean;
  onRolledBack: (record: HomepageRecord) => void;
}

function errorText(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 404) return '发布记录不存在，可能已被清理，请刷新历史。';
    if (error.status === 409) return '线上版本已被他人更新，请关闭抽屉刷新后重试。';
    if (error.status === 403) return '没有回滚权限（home.page.publish）。';
  }
  return error instanceof Error && error.message ? error.message : '回滚失败';
}

export default function HomepageReleaseDrawer({
  open,
  onClose,
  currentVersion,
  canRollback,
  onRolledBack,
}: HomepageReleaseDrawerProps) {
  const { message } = App.useApp();
  const [previewRelease, setPreviewRelease] = useState<HomepageRelease | null>(null);
  const [rollingVersion, setRollingVersion] = useState<number | null>(null);

  const query = useQuery({
    queryKey: ['home', 'releases'],
    queryFn: () => homeApi.listReleases(20),
    enabled: open,
    retry: false,
  });

  const previewContent = useMemo<HomepageContent | null>(() => {
    if (!previewRelease?.contentJson) return null;
    try {
      return normalizeHomepageContent(JSON.parse(previewRelease.contentJson));
    } catch {
      return null;
    }
  }, [previewRelease]);

  const handleRollback = async (release: HomepageRelease) => {
    const version = toVersionNumber(release.version);
    setRollingVersion(version);
    try {
      const record = await homeApi.rollback(version);
      message.success(`已回滚到 v${version}，线上版本为 v${toVersionNumber(record.version)}`);
      await query.refetch();
      onRolledBack(record);
    } catch (error) {
      message.error(errorText(error));
    } finally {
      setRollingVersion(null);
    }
  };

  return (
    <>
      <Drawer
        title="发布历史"
        width={760}
        open={open}
        onClose={onClose}
        destroyOnHidden
        extra={<Text type="secondary">最多保留最近 20 个版本</Text>}
      >
        {query.isError ? (
          <Alert
            type="error"
            showIcon
            message="发布历史加载失败"
            description={query.error instanceof Error ? query.error.message : '请稍后重试'}
            action={<Button onClick={() => query.refetch()}>重试</Button>}
          />
        ) : (
          <Table<HomepageRelease>
            scroll={{ x: 'max-content' }}
            rowKey={(row) => String(row.version)}
            loading={query.isPending}
            dataSource={query.data?.releases ?? []}
            pagination={false}
            size="small"
            locale={{ emptyText: <Empty description="暂无发布记录，发布后可在这里回滚" /> }}
            columns={[
              {
                title: '版本',
                dataIndex: 'version',
                width: 120,
                render: (value) => {
                  const version = toVersionNumber(value);
                  const isCurrent = version === currentVersion;
                  return (
                    <Space size={6}>
                      <Text strong>v{version}</Text>
                      {isCurrent ? <Tag color="blue">当前线上</Tag> : null}
                    </Space>
                  );
                },
              },
              {
                title: '发布时间',
                dataIndex: 'publishedAt',
                width: 170,
                render: (value: string | undefined) =>
                  value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '—',
              },
              { title: '操作人', dataIndex: 'operator', width: 120, render: (v?: string) => v || '—' },
              { title: '备注', dataIndex: 'note', render: (v?: string) => v || '—' },
              {
                title: '操作',
                fixed: 'right',
                width: 150,
                render: (_, row) => (
                  <Space size={4}>
                    <Button type="link" size="small" onClick={() => setPreviewRelease(row)}>
                      预览
                    </Button>
                    {canRollback ? (
                      <Popconfirm
                        title={`回滚到 v${toVersionNumber(row.version)}？`}
                        description="线上内容会被该版本覆盖；草稿不受影响。"
                        okText="确认回滚"
                        cancelText="取消"
                        onConfirm={() => handleRollback(row)}
                      >
                        <Button
                          type="link"
                          size="small"
                          danger
                          loading={rollingVersion === toVersionNumber(row.version)}
                          disabled={rollingVersion !== null}
                        >
                          回滚
                        </Button>
                      </Popconfirm>
                    ) : null}
                  </Space>
                ),
              },
            ]}
          />
        )}
      </Drawer>

      <Modal
        title={previewRelease ? `预览 v${toVersionNumber(previewRelease.version)}` : '预览发布版本'}
        open={Boolean(previewRelease)}
        onCancel={() => setPreviewRelease(null)}
        footer={null}
        width="92vw"
        styles={{ body: { padding: 0, height: '80vh', overflow: 'auto', background: '#eef2f7' } }}
      >
        {previewContent ? (
          <div style={{ maxWidth: 1200, margin: '0 auto', boxShadow: '0 20px 60px rgba(15, 23, 42, 0.18)' }}>
            <HomepagePreview content={previewContent} />
          </div>
        ) : (
          <Alert type="warning" showIcon message="该版本内容已损坏，无法预览" />
        )}
      </Modal>
    </>
  );
}
