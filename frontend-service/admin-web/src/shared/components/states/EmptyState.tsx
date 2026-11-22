import { Button, Empty, Flex, Space, Typography } from 'antd';

const { Text } = Typography;

interface EmptyStateAction {
  text: string;
  onClick: () => void;
}

interface EmptyStateProps {
  description: string;
  /** 解释下一步可以做什么，避免只有一句「暂无数据」。 */
  hint?: string;
  action?: EmptyStateAction;
}

export function EmptyState({ description, hint, action }: EmptyStateProps) {
  return (
    <Flex justify="center" align="center" style={{ padding: '48px 0' }}>
      <Empty
        image={Empty.PRESENTED_IMAGE_SIMPLE}
        description={
          <Space direction="vertical" size={4}>
            <Text strong>{description}</Text>
            <Text type="secondary" style={{ fontSize: 12 }}>
              {hint || '调整筛选条件，或从右上角新建一条。'}
            </Text>
          </Space>
        }
      >
        {action ? <Button type="primary" onClick={action.onClick}>{action.text}</Button> : null}
      </Empty>
    </Flex>
  );
}