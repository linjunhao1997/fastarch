import { useMemo, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Spin,
  Row,
  Space,
  Statistic,
  Tag,
  Typography,
} from 'antd';
import {
  ArrowRightOutlined,
  CloudServerOutlined,
  DeploymentUnitOutlined,
  GlobalOutlined,
  HistoryOutlined,
  MessageOutlined,
  SafetyOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import { Navigate, useNavigate } from 'react-router-dom';
import { LOGIN_PATH } from '@/app/routes';
import { request } from '@/shared/api/request';
import { profileApi } from '@/iam/api/iam';
import { setConsole, type ConsoleKinds } from '@/shared/api/app-context';
import { layoutTokens, themeTokens } from '@/shared/theme';
import {
  WORKSPACE_PATH,
  filterAdmittedServices,
  getRecentServices,
  openCicdConsole,
  recordServiceVisit,
  type ServiceCode,
} from '@/shared/navigation/serviceRegistry';
import type { Member } from '@/flow/types/flow';

const { Text, Title, Paragraph } = Typography;

interface CicdOverview {
  pending_approvals?: number;
  runs?: Array<{ status?: string }>;
}

const SERVICE_ICONS: Record<ServiceCode, ReactNode> = {
  iam: <SafetyOutlined />,
  sender: <MessageOutlined />,
  flow: <UnorderedListOutlined />,
  home: <GlobalOutlined />,
  cicd: <DeploymentUnitOutlined />,
  cd: <CloudServerOutlined />,
};

const SERVICE_ACCENTS: Record<ServiceCode, string> = {
  iam: '#2563eb',
  sender: '#0891b2',
  flow: '#7c3aed',
  home: '#059669',
  cicd: '#d97706',
  cd: '#0ea5e9',
};

function greeting(): string {
  const hour = new Date().getHours();
  if (hour < 6) return '凌晨好';
  if (hour < 12) return '早上好';
  if (hour < 18) return '下午好';
  return '晚上好';
}

/**
 * 登录后的工作台。
 *
 * 与旧「控制台选择页」不同：这里先回答“我现在要处理什么”，再提供应用入口。
 * 入口按服务端准入清单过滤（profile.applications），未接入的应用不展示；
 * 每个入口进入后仍可在顶部导航切换。
 */
export default function ConsoleSelectPage() {
  const navigate = useNavigate();

  // 登录态由 HttpOnly Cookie 承载：profile 请求失败时 request 统一跳转登录页。
  const profileQuery = useQuery({
    queryKey: ['profile', 'my'],
    queryFn: profileApi.get,
    retry: false,
  });
  const authenticated = profileQuery.isSuccess;
  // 服务入口按服务端准入清单过滤（唯一事实源是 profile.applications）。
  // 加载中 applications 缺省 → filterAdmittedServices 返回空，先不渲染入口，避免闪现未接入应用。
  const admittedServices = filterAdmittedServices(profileQuery.data?.applications);
  const admittedCodes = new Set(admittedServices.map((service) => service.code));
  const hasFlowAccess = admittedCodes.has('flow');
  const hasCicdAccess = admittedCodes.has('cicd');
  const hasAnyTodo = hasFlowAccess || hasCicdAccess;

  // Flow 的待办统计只走一次轻量读取；未接入 flow 时连请求都不发（避免越权探测）。
  const flowQuery = useQuery<Member>({
    queryKey: ['workspace', 'flow-me'],
    queryFn: () =>
      request<Member>('/flow/me', {
        headers: { 'X-Fa-App-Code': 'flow' },
      }),
    enabled: authenticated && admittedCodes.has('flow'),
    retry: false,
  });

  // CICD 通过同源 /cicd 反向代理读取 overview；未接入 CICD 时不发请求。
  const cicdQuery = useQuery<CicdOverview | null>({
    queryKey: ['workspace', 'cicd-overview'],
    queryFn: async () => {
      const response = await fetch('/cicd/api/overview', { credentials: 'include' });
      if (!response.ok) return null;
      return (await response.json()) as CicdOverview;
    },
    enabled: authenticated && admittedCodes.has('cicd'),
    retry: false,
  });

  const displayName = profileQuery.data?.nickname || profileQuery.data?.username || '你';
  const flow = flowQuery.data;
  const cicd = cicdQuery.data;
  const pendingApprovals = Number(cicd?.pending_approvals ?? 0);
  const failedRuns = (cicd?.runs ?? []).filter((run) => run.status === 'failed').length;
  const todoCount =
    (flow?.readyTasks ?? 0)
    + (flow?.openQuestions ?? 0)
    + (flow?.blockedTasks ?? 0)
    + pendingApprovals
    + failedRuns;
  // 最近访问只展示仍准入的服务：切换账号/撤销准入后不残留旧入口。
  const recent = useMemo(
    () => getRecentServices().filter((item) => admittedCodes.has(item.code)),
    [admittedServices],
  );

  if (profileQuery.isError) return <Navigate to={LOGIN_PATH} replace />;
  if (!authenticated) {
    return (
      <Flex justify="center" align="center" style={{ height: '100vh' }}>
        <Spin size="large" tip="加载中..." />
      </Flex>
    );
  }

  const goService = (code: ConsoleKinds, path: string, focus?: string) => {
    recordServiceVisit(code);
    setConsole(code);
    navigate(focus ? `${path}?${focus}` : path);
  };

  const openFlow = (focus?: string) => goService('flow', '/flow', focus);
  const openQuestions = () => goService('flow', '/flow/questions');

  return (
    <div
      style={{
        minHeight: '100vh',
        padding: `${layoutTokens.sectionGap * 4}px ${layoutTokens.contentPadding}px ${layoutTokens.sectionGap * 5}px`,
        background: `
          radial-gradient(circle at 10% 0%, rgba(37, 99, 235, 0.12) 0%, transparent 42%),
          radial-gradient(circle at 100% 10%, rgba(124, 58, 237, 0.08) 0%, transparent 36%),
          ${layoutTokens.backgroundGradient}
        `,
      }}
    >
      <div style={{ maxWidth: 1180, margin: '0 auto' }}>
        <Flex justify="space-between" align="flex-start" gap={24} wrap="wrap">
          <div>
            <Text type="secondary" style={{ letterSpacing: '0.08em', fontSize: 12 }}>
              FASTARCH · 工作台
            </Text>
            <Title level={2} style={{ margin: '10px 0 6px' }}>
              {greeting()}，{displayName}
            </Title>
            <Paragraph type="secondary" style={{ margin: 0, fontSize: 14 }}>
              {todoCount > 0
                ? `今天有 ${todoCount} 项待处理，先处理最影响交付的一件事。`
                : '今天没有紧急待办，可以从最近访问或继续浏览应用。'}
            </Paragraph>
          </div>
          <Space wrap>
            {admittedCodes.has('iam') ? (
              <Button
                icon={<HistoryOutlined />}
                onClick={() => {
                  recordServiceVisit('iam');
                  setConsole('iam');
                  navigate('/');
                }}
              >
                身份认证平台
              </Button>
            ) : null}
            {admittedCodes.has('cicd') ? (
              <Button type="primary" icon={<DeploymentUnitOutlined />} onClick={openCicdConsole}>
                打开 CICD
              </Button>
            ) : null}
          </Space>
        </Flex>

        <Row gutter={[16, 16]} style={{ marginTop: 28 }}>
          {hasAnyTodo ? (
            <Col xs={24} lg={16}>
              <Card
                title="待我处理"
                extra={<Text type="secondary" style={{ fontSize: 12 }}>按影响交付的顺序排列</Text>}
                styles={{ body: { padding: 16 } }}
              >
                <Row gutter={[12, 12]}>
                  {hasFlowAccess ? (
                    <>
                      <Col xs={24} sm={12} xl={6}>
                        <Card size="small" hoverable onClick={() => openFlow('focus=ready')}>
                          <Statistic
                            title="Flow 可开工"
                            value={flow?.readyTasks ?? 0}
                            valueStyle={{ color: themeTokens.colorSuccess, fontSize: 26 }}
                          />
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            {flow ? `${flow.currentRole?.name || '当前角色'} 名下` : '进入任务工作台'}
                          </Text>
                        </Card>
                      </Col>
                      <Col xs={24} sm={12} xl={6}>
                        <Card size="small" hoverable onClick={openQuestions}>
                          <Statistic
                            title="待我回答"
                            value={flow?.openQuestions ?? 0}
                            valueStyle={{ color: themeTokens.colorWarning, fontSize: 26 }}
                          />
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            共 {flow?.blockedTasks ?? 0} 个任务被卡住
                          </Text>
                        </Card>
                      </Col>
                      <Col xs={24} sm={12} xl={6}>
                        <Card size="small" hoverable onClick={() => openFlow('focus=blocked')}>
                          <Statistic
                            title="Flow 被阻塞"
                            value={flow?.blockedTasks ?? 0}
                            valueStyle={{ color: '#d46b08', fontSize: 26 }}
                          />
                          <Text type="secondary" style={{ fontSize: 12 }}>先闭环问题，再开工</Text>
                        </Card>
                      </Col>
                    </>
                  ) : null}
                  {hasCicdAccess ? (
                    <Col xs={24} sm={12} xl={6}>
                      <Card size="small" hoverable onClick={openCicdConsole}>
                        <Statistic
                          title="CICD 待审批"
                          value={pendingApprovals}
                          valueStyle={{ color: '#b45309', fontSize: 26 }}
                        />
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {failedRuns > 0 ? `${failedRuns} 次失败运行待查看` : '生产发布门禁'}
                        </Text>
                      </Card>
                    </Col>
                  ) : null}
                </Row>

                {flowQuery.isError && hasCicdAccess && !cicd ? (
                  <Alert
                    type="info"
                    showIcon
                    style={{ marginTop: 14 }}
                    message="跨服务待办暂时不可用"
                    description="仍可从下方应用入口进入各控制台；这不影响已有权限和登录态。"
                  />
                ) : null}
              </Card>
            </Col>
          ) : null}

          <Col xs={24} lg={hasAnyTodo ? 8 : 24}>
            <Card
              title="最近访问"
              extra={<Text type="secondary" style={{ fontSize: 12 }}>本机记录</Text>}
              styles={{ body: { padding: recent.length ? 8 : 16 } }}
            >
              {recent.length === 0 ? (
                <Empty
                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                  description="还没有访问记录，先进入一个应用"
                />
              ) : (
                <Space direction="vertical" size={0} style={{ width: '100%' }}>
                  {recent.map((item) => {
                    const service = admittedServices.find((entry) => entry.code === item.code);
                    if (!service) return null;
                    return (
                      <Button
                        key={item.code}
                        type="text"
                        block
                        onClick={() =>
                          service.kind === 'external'
                            ? openCicdConsole()
                            : goService(service.code as ConsoleKinds, service.path)
                        }
                        style={{ justifyContent: 'space-between', padding: '10px 8px' }}
                      >
                        <Space>
                          <span style={{ color: SERVICE_ACCENTS[service.code] }}>{SERVICE_ICONS[service.code]}</span>
                          <span>{service.label}</span>
                        </Space>
                        <ArrowRightOutlined style={{ color: '#94a3b8' }} />
                      </Button>
                    );
                  })}
                </Space>
              )}
            </Card>
          </Col>
        </Row>

        <Card
          title="我的应用"
          extra={<Text type="secondary" style={{ fontSize: 12 }}>点击进入对应服务</Text>}
          style={{ marginTop: 16 }}
          styles={{ body: { padding: 16 } }}
        >
          <Row gutter={[12, 12]}>
            {admittedServices.length === 0 ? (
              <Col span={24}>
                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无可访问的应用" />
              </Col>
            ) : admittedServices.map((service) => (
              <Col key={service.code} xs={24} sm={12} lg={8} xl={service.code === 'cicd' ? 8 : 4}>
                <Card
                  size="small"
                  hoverable
                  onClick={() =>
                    service.kind === 'external'
                      ? openCicdConsole()
                      : goService(service.code as ConsoleKinds, service.path)
                  }
                  style={{ height: '100%', borderColor: 'rgba(15, 23, 42, 0.08)' }}
                >
                  <Space direction="vertical" size={8} style={{ width: '100%' }}>
                    <Flex align="center" justify="space-between">
                      <span style={{ fontSize: 24, color: SERVICE_ACCENTS[service.code] }}>
                        {SERVICE_ICONS[service.code]}
                      </span>
                      {service.kind === 'external' ? <Tag color="orange">独立部署</Tag> : null}
                    </Flex>
                    <Text strong>{service.label}</Text>
                    <Text type="secondary" style={{ fontSize: 12, minHeight: 36 }}>
                      {service.description}
                    </Text>
                  </Space>
                </Card>
              </Col>
            ))}
          </Row>
        </Card>

        <Flex justify="space-between" align="center" wrap="wrap" gap={8} style={{ marginTop: 20 }}>
          <Text type="secondary" style={{ fontSize: 12 }}>
            点击应用即可进入，顶部导航可随时切换
          </Text>
          <Button type="link" onClick={() => navigate(WORKSPACE_PATH)}>
            刷新工作台
          </Button>
        </Flex>
      </div>
    </div>
  );
}
