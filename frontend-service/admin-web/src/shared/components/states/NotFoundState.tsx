import { Link, useLocation } from 'react-router-dom';
import { Button, Flex, Result } from 'antd';

/**
 * 全站 404 兜底（宪法 XI：每个路由必须解析到真实页面，禁止框架默认错误页/空白页）。
 * 挂在路由表末尾的 `path: '*'`，未注册地址（过期书签、已下线菜单、手输错误）统一落这里。
 */
export function NotFoundState() {
  const location = useLocation();
  return (
    <Flex justify="center" align="center" style={{ padding: '48px 0' }}>
      <Result
        status="404"
        title="页面不存在"
        subTitle={`地址 ${location.pathname} 未注册，可能来自过期书签或已下线的菜单。`}
        extra={
          <Link to="/console-select">
            <Button type="primary">返回控制台选择</Button>
          </Link>
        }
      />
    </Flex>
  );
}
