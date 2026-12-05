import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, Dropdown, Flex, Grid, Space } from 'antd';
import {
  AppstoreOutlined,
  CloudServerOutlined,
  DeploymentUnitOutlined,
  GlobalOutlined,
  HomeOutlined,
  MessageOutlined,
  SafetyOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import { useNavigate } from 'react-router-dom';
import { setConsole, type ConsoleKinds } from '@/shared/api/app-context';
import { useConsole } from '@/shared/context/console-context';
import { profileApi } from '@/iam/api/iam';
import {
  WORKSPACE_PATH,
  filterAdmittedServices,
  isConsoleCode,
  openCicdConsole,
  recordServiceVisit,
  type ServiceCode,
  type ServiceEntry,
} from '@/shared/navigation/serviceRegistry';

const ICONS: Record<ServiceCode, ReactNode> = {
  iam: <SafetyOutlined />,
  sender: <MessageOutlined />,
  flow: <UnorderedListOutlined />,
  home: <GlobalOutlined />,
  cicd: <DeploymentUnitOutlined />,
  cd: <CloudServerOutlined />,
};

/**
 * 跨服务导航：工作台 + 4 个内置控制台 + CICD。
 *
 * 内置服务仍在同一个 admin-web 内，点击时先锁定 console（决定菜单/字典/API 前缀）
 * 再跳到对应路由子树；CICD 是独立部署，使用同主机 Cookie SSO 新标签页打开。
 */
export default function ServiceNav() {
  const navigate = useNavigate();
  const { console: currentConsole } = useConsole();
  const screens = Grid.useBreakpoint();
  // 顶部导航只展示已接入应用；与工作台共用 ['profile','my'] 缓存，不额外发请求。
  const profileQuery = useQuery({ queryKey: ['profile', 'my'], queryFn: profileApi.get });
  const admittedServices = filterAdmittedServices(profileQuery.data?.applications);

  const goWorkspace = () => navigate(WORKSPACE_PATH);

  const goService = (service: ServiceEntry) => {
    if (service.kind === 'external') {
      openCicdConsole();
      return;
    }
    if (!isConsoleCode(service.code)) return;
    recordServiceVisit(service.code);
    setConsole(service.code as ConsoleKinds);
    navigate(service.path);
  };

  const internalItems = admittedServices.filter((service) => service.kind === 'internal');
  const cicdEntry = admittedServices.find((service) => service.code === 'cicd');
  const activeStyle = {
    background: 'rgba(37, 99, 235, 0.10)',
    color: '#1d4ed8',
    fontWeight: 600,
  } as const;

  if (!screens.lg) {
    const menuItems = [
      {
        key: WORKSPACE_PATH,
        icon: <HomeOutlined />,
        label: '工作台',
        onClick: goWorkspace,
      },
      ...admittedServices.map((service) => ({
        key: service.code,
        icon: ICONS[service.code],
        label: service.label,
        onClick: () => goService(service),
      })),
    ];
    return (
      <Dropdown menu={{ items: menuItems }} trigger={['click']}>
        <Button icon={<AppstoreOutlined />}>切换服务</Button>
      </Dropdown>
    );
  }

  return (
    <Flex align="center" gap={4} style={{ minWidth: 0, overflow: 'hidden' }}>
      <Button
        type="text"
        size="small"
        icon={<HomeOutlined />}
        onClick={goWorkspace}
        style={{ whiteSpace: 'nowrap' }}
      >
        工作台
      </Button>
      <div style={{ width: 1, height: 20, background: 'rgba(15, 23, 42, 0.10)', margin: '0 6px' }} />
      <Space size={2} wrap={false}>
        {internalItems.map((service) => (
          <Button
            key={service.code}
            type="text"
            size="small"
            icon={ICONS[service.code]}
            onClick={() => goService(service)}
            style={{
              whiteSpace: 'nowrap',
              ...(currentConsole === service.code ? activeStyle : null),
            }}
          >
            {service.label}
          </Button>
        ))}
        {cicdEntry ? (
          <Button
            type="text"
            size="small"
            icon={ICONS.cicd}
            onClick={() => goService(cicdEntry)}
            style={{ whiteSpace: 'nowrap' }}
          >
            CICD
          </Button>
        ) : null}
      </Space>
    </Flex>
  );
}
