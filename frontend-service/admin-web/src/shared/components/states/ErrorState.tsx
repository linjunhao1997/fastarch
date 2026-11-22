import { Button, Result, Flex, Space, Typography } from 'antd';

const { Text } = Typography;

interface ErrorStateProps {
  message: string;
  hint?: string;
  onRetry: () => void;
}

export function ErrorState({ message, hint, onRetry }: ErrorStateProps) {
  return (
    <Flex justify="center" align="center" style={{ padding: '48px 0' }}>
      <Result
        status="error"
        title="请求失败"
        subTitle={
          <Space direction="vertical" size={4}>
            <Text>{message}</Text>
            <Text type="secondary" style={{ fontSize: 12 }}>
              {hint || '先重试；仍失败时检查网络或联系管理员确认服务状态。'}
            </Text>
          </Space>
        }
        extra={<Button type="primary" onClick={onRetry}>重试</Button>}
      />
    </Flex>
  );
}