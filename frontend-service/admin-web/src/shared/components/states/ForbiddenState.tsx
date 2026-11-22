import { Button, Flex, Result } from 'antd';
import { useNavigate } from 'react-router-dom';

interface ForbiddenStateProps {
  message?: string;
}

export function ForbiddenState({ message }: ForbiddenStateProps) {
  const navigate = useNavigate();
  return (
    <Flex justify="center" align="center" style={{ padding: '48px 0' }}>
      <Result
        status="403"
        title="没有访问权限"
        subTitle={message || '当前账号没有该操作的权限。请联系管理员分配角色，或回到工作台处理其他待办。'}
        extra={
          <Button type="primary" onClick={() => navigate('/console-select')}>
            回到工作台
          </Button>
        }
      />
    </Flex>
  );
}
