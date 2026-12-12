import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Avatar, Button, Dropdown, Empty, Flex, Layout, Menu, Result, Select, Spin, Tooltip } from 'antd';
import { AppstoreOutlined, MenuFoldOutlined, MenuUnfoldOutlined, SafetyOutlined, UserOutlined } from '@ant-design/icons';
import { Outlet, useLocation, useMatches, useNavigate } from 'react-router';
import AutoBreadcrumb from '@/shared/components/AutoBreadcrumb';
import ServiceNav from '@/app/ServiceNav';
import {
  buildMenuItemsFromTree,
  collectMenuLeafPaths,
  collectRouteMeta,
  routes,
} from '@/app/router';
import { usePermissions } from '@/shared/hooks/permission-context';
import { authApi, profileApi } from '@/iam/api/iam';
import { menuApi } from '@/shared/api/menu-dict-api';
import { clearRequestAppScope, clearRequestDataScope } from '@/shared/api/request';
import { clearConsole, getConsole } from '@/shared/api/app-context';
import { useConsole } from '@/shared/context/console-context';
import { useDataScope } from '@/shared/context/data-scope-context';
import { layoutTokens, themeTokens } from '@/shared/theme';

const { Header, Sider, Content } = Layout;

function clearCookie(name: string): void {
  document.cookie = `${name}=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;`;
}

async function handleLogout(navigate: ReturnType<typeof useNavigate>) {
  try {
    // 服务端清除 HttpOnly authorization Cookie；失败也要清理本地状态。
    await authApi.logout();
  } catch {
    // 登出接口失败不阻断本地清理。
  } finally {
    clearCookie('access_token');
    localStorage.removeItem('access_token');
    clearConsole();
    clearRequestDataScope();
    clearRequestAppScope();
    navigate('/login');
  }
}

// 路由直访守卫（重构 #4：权限码是唯一授权词汇）：未持有 handle.permission
// 声明的权限码时重定向首页并提示无权限；菜单可见性另由服务端 my-menu-tree 过滤。
function PermissionGate() {
  const { hasPermission, loading } = usePermissions();
  const location = useLocation();
  const permission = useMatches()
    .map((match) => (match.handle as { permission?: string } | undefined)?.permission)
    .filter(Boolean)
    .pop();

  if (loading) {
    return (
      <Flex justify="center" align="center" style={{ height: '50vh' }}>
        <Spin size="large" tip="加载中..." />
      </Flex>
    );
  }
  if (permission && !hasPermission(permission)) {
    return <ForbiddenPage permission={permission} />;
  }
  return <Outlet key={location.pathname} />;
}

function ForbiddenPage({ permission }: { permission: string }) {
  const navigate = useNavigate();
  return (
    <Flex justify="center" align="center" style={{ minHeight: '60vh' }}>
      <Result
        status="403"
        title="没有访问权限"
        subTitle={`当前账号未持有 ${permission} 权限。请联系管理员分配角色，或回到工作台继续处理其他待办。`}
        extra={
          <Flex gap={8}>
            <Button onClick={() => navigate(-1)}>返回上一页</Button>
            <Button type="primary" onClick={() => navigate('/console-select')}>回到工作台</Button>
          </Flex>
        }
      />
    </Flex>
  );
}

export default function IndexPage() {
  const [collapsed, setCollapsed] = useState(false);
  const location = useLocation();
  const navigate = useNavigate();
  const { label: consoleLabel } = useConsole();
  const { permissionCodes } = usePermissions();
  const {
    namespaceCode,
    currentNamespace,
    namespaces,
    isAdmin,
    loading: scopeLoading,
    setNamespaceCode,
    applications,
    appCode,
    currentApplication,
    setAppCode,
  } = useDataScope();
  // 右上角显示当前登录用户的昵称（缺失时回落用户名），与登录缓存同源。
  const { data: profile } = useQuery({ queryKey: ['profile', 'my'], queryFn: profileApi.get });
  const displayName = profile?.nickname || profile?.username || '用户';
  const enabledScopes = useMemo(
    () => namespaces.filter((space) => space.status === 'enabled'),
    [namespaces],
  );
  // 管理范围下拉仅 IAM 控制台展示：账号/角色/权限码/凭证按 X-Fa-App-Code 隔离
  // （ADR-0008/0010 双轨），其它控制台的业务数据走 namespace 维度。
  const isIamConsole = getConsole() === 'iam';
  const enabledApplications = useMemo(
    () => applications.filter((item) => item.status === 'enabled'),
    [applications],
  );

  // 菜单树：服务端按宿主固定 appId 返回全量启用菜单（纯码门槛裁决）；
  // 可见性由前端按菜单 permission_code 与用户快照码过滤。
  const menuTreeQuery = useQuery({
    // queryKey 带 console 仅为按控制台隔离缓存（菜单/字典前缀由当前控制台决定）
    queryKey: ['my-menu-tree', getConsole()],
    queryFn: () => menuApi.listMyTree(),
    placeholderData: (previous) => previous,
    retry: 1,
  });

  // 菜单由服务端菜单树直接渲染（重构 #6）：层级/名称/图标/顺序取自 t_menu，
  // 跳转按 menu.path 匹配路由表；未知 path 跳过并告警。
  // 展示门槛（ADR 0002）：再按菜单 permission_code 与用户持有码二次过滤显隐。
  const routeMeta = useMemo(() => collectRouteMeta(routes), []);
  const menuItems = useMemo(
    () => buildMenuItemsFromTree(menuTreeQuery.data?.roots ?? [], routeMeta, permissionCodes, isAdmin),
    [menuTreeQuery.data, routeMeta, permissionCodes, isAdmin],
  );

  // 选中态：取当前 pathname 的最长已注册菜单 path 前缀（create/edit 等子页高亮列表项）
  const selectedKeys = useMemo(() => {
    const leafPaths = collectMenuLeafPaths(menuTreeQuery.data?.roots ?? []);
    const hit = leafPaths
      .filter((p) => location.pathname === p || location.pathname.startsWith(`${p}/`))
      .sort((a, b) => b.length - a.length)[0];
    return hit ? [hit] : [];
  }, [menuTreeQuery.data, location.pathname]);

  const renderSiderBody = () => {
    // 菜单树加载中（且无旧数据可保留）；isLoading 仅在真实请求中为 true，
    // 避免 enabled=false 时 isPending 恒真造成永久转圈
    if (menuTreeQuery.isLoading && !menuTreeQuery.data) {
      return (
        <Flex justify="center" align="center" style={{ padding: 32 }}>
          <Spin tip="加载菜单..." />
        </Flex>
      );
    }
    // 菜单树异常（且无旧菜单可保留）时给出可重试的错误态
    if (menuTreeQuery.isError && !menuTreeQuery.data) {
      return (
        <Flex vertical gap={8} align="center" style={{ padding: 24 }}>
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="菜单加载失败" />
          <Button size="small" onClick={() => void menuTreeQuery.refetch()}>重试</Button>
        </Flex>
      );
    }
    if (menuItems.length === 0) {
      return (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description="暂无可用菜单，请联系管理员分配角色菜单"
          style={{ padding: 24 }}
        />
      );
    }
    return (
      <Menu
        mode="inline"
        selectedKeys={selectedKeys}
        items={menuItems}
        onClick={({ key }) => {
          // 叶子菜单 key = menu.path（绝对路径），目录节点 key 以 dir- 前缀不可跳转
          if (typeof key === 'string' && key.startsWith('/')) navigate(key);
        }}
        style={{ height: `calc(100vh - ${layoutTokens.headerHeight + 72}px)`, borderRight: 0 }}
      />
    );
  };

  return (
    <Layout style={{ height: '100vh', display: 'flex' }}>
      <Sider
        collapsible
        collapsed={collapsed}
        trigger={null}
        width={layoutTokens.sidebarWidth}
        style={{
          background: themeTokens.colorBgContainer,
          borderRight: `1px solid ${themeTokens.colorBorder}`,
          position: 'relative',
          boxShadow: themeTokens.sidebarShadow,
        }}
      >
        <div
          style={{
            height: layoutTokens.headerHeight,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            fontWeight: 600,
            color: themeTokens.colorPrimary,
            borderBottom: `1px solid ${themeTokens.colorBorder}`,
            padding: collapsed ? 0 : '0 8px',
            whiteSpace: 'nowrap',
            overflow: 'hidden',
          }}
        >
          {collapsed ? 'FA' : consoleLabel}
        </div>
        {/* 数据范围切换（ADR-0010）：与控制台正交。选中项作为 X-Fa-Namespace-Code 下发，
            决定列表/详情过滤哪个 namespace 的数据；application 仅决定功能配置。
            超管（ADR-0009）旁路数据范围，不展示切换器、也不发范围头——后端解析范围头
            在 isAdmin 旁路前执行，admin 带陈旧 code 会被准入校验误拒。 */}
        {!isAdmin && (
          <div
            style={{
              padding: collapsed ? layoutTokens.sectionGap : `${layoutTokens.sectionGap}px ${layoutTokens.sectionGap * 2}px`,
              borderBottom: `1px solid ${themeTokens.colorBorder}`,
            }}
          >
            {collapsed ? (
              <Dropdown
                trigger={['click']}
                placement="bottomLeft"
                menu={{
                  selectedKeys: namespaceCode ? [namespaceCode] : [],
                  items: enabledScopes.map((space) => ({
                    key: space.code,
                    label: space.name,
                    onClick: () => setNamespaceCode(space.code),
                  })),
                }}
              >
                <Tooltip title={`数据范围：${currentNamespace?.name ?? '未选择'}`} placement="right">
                  <Button type="text" icon={<AppstoreOutlined />} block />
                </Tooltip>
              </Dropdown>
            ) : (
              <>
                <div style={{ fontSize: 12, color: 'rgba(0, 0, 0, 0.45)', marginBottom: 6 }}>
                  数据范围
                </div>
                <Select
                  value={namespaceCode || undefined}
                  onChange={setNamespaceCode}
                  loading={scopeLoading}
                  placeholder="请选择数据范围"
                  style={{ width: '100%' }}
                  options={enabledScopes.map((space) => ({ value: space.code, label: space.name }))}
                />
              </>
            )}
          </div>
        )}
        {/* 管理范围（IAM 控制台专属，ADR-0008/0010 双轨）：选中项作为 X-Fa-App-Code 下发，
            决定账号/角色/权限码/凭证列表过滤哪个应用的数据；无默认落地应用，
            未选择时后端 fail-closed（列表为空）。超管旁路，不展示、不下发（ADR-0009）。 */}
        {!isAdmin && isIamConsole && (
          <div
            style={{
              padding: collapsed ? layoutTokens.sectionGap : `${layoutTokens.sectionGap}px ${layoutTokens.sectionGap * 2}px`,
              borderBottom: `1px solid ${themeTokens.colorBorder}`,
            }}
          >
            {collapsed ? (
              <Dropdown
                trigger={['click']}
                placement="bottomLeft"
                menu={{
                  selectedKeys: appCode ? [appCode] : [],
                  items: enabledApplications.map((item) => ({
                    key: item.code,
                    label: item.name,
                    onClick: () => setAppCode(item.code),
                  })),
                }}
              >
                <Tooltip title={`管理范围：${currentApplication?.name ?? '未选择'}`} placement="right">
                  <Button type="text" icon={<SafetyOutlined />} block />
                </Tooltip>
              </Dropdown>
            ) : (
              <>
                <div style={{ fontSize: 12, color: 'rgba(0, 0, 0, 0.45)', marginBottom: 6 }}>
                  管理范围
                </div>
                <Select
                  value={appCode || undefined}
                  onChange={setAppCode}
                  loading={scopeLoading}
                  placeholder="选择要管理的应用"
                  style={{ width: '100%' }}
                  options={enabledApplications.map((item) => ({ value: item.code, label: item.name }))}
                />
              </>
            )}
          </div>
        )}
        {renderSiderBody()}
        {menuTreeQuery.isFetching && !!menuTreeQuery.data ? (
          <Spin size="small" style={{ position: 'absolute', right: 12, bottom: 12 }} />
        ) : null}
      </Sider>
      <Layout>
        <Header
          style={{
            padding: `0 ${layoutTokens.contentPadding}px`,
            background: themeTokens.colorBgContainer,
            display: 'flex',
            alignItems: 'center',
            gap: 12,
            overflow: 'hidden',
          }}
        >
          <Button
            type="text"
            aria-label={collapsed ? '展开侧栏' : '收起侧栏'}
            icon={collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
            onClick={() => setCollapsed(!collapsed)}
            style={{ color: themeTokens.colorPrimary, marginLeft: -8, flexShrink: 0 }}
          />
          <ServiceNav />
          <div style={{ flex: 1 }} />
          <Dropdown
            menu={{ items: [{ key: 'logout', label: '退出登录', onClick: () => handleLogout(navigate) }] }}
          >
            <Flex align="center" gap={12}>
              <Avatar style={{ backgroundColor: themeTokens.colorPrimary }} icon={<UserOutlined />} />
              <span>{displayName}</span>
            </Flex>
          </Dropdown>
        </Header>
        <div style={{ padding: themeTokens.sizeUnit * 2 }}>
          <AutoBreadcrumb />
        </div>
        <Content
          style={{
            padding: themeTokens.sizeUnit * 2,
            overflow: 'auto',
            background: themeTokens.colorBgLayout,
          }}
        >
          <PermissionGate />
        </Content>
      </Layout>
    </Layout>
  );
}
