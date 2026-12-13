/**
 * sender 控制台路由子树（ADR 0007：单工程双控制台）。
 * 挂载在 /sender 控制台根下，children 相对路径拼成绝对路径后与 sender 菜单种子
 * （/sender/records、/sender/templates）精确匹配。
 *
 * 每个叶子路由声明 handle.breadcrumb（面包屑末级）与 handle.permission
 * （直访守卫 + 服务端菜单的「路由表有对应页面」判定），与 cd/flow 控制台保持同一约定。
 */
import { lazy } from 'react';
import type { RouteObject } from 'react-router-dom';

const HomePage = lazy(() => import('@/app/HomePage'));
const RecordListPage = lazy(() => import('@/sender/pages/RecordListPage'));
const TemplateManagementPage = lazy(() => import('@/sender/pages/TemplateManagementPage'));
const ChannelsPage = lazy(() => import('@/sender/pages/ChannelsPage'));
const DeadLetterPage = lazy(() => import('@/sender/pages/DeadLetterPage'));
const MenuManagementPage = lazy(() => import('@/shared/pages/MenuManagementPage'));
const DictManagementPage = lazy(() => import('@/shared/pages/DictManagementPage'));

import { withSuspense } from '@/shared/components/withSuspense';
import { PERMISSIONS } from '@/shared/types/permissions';

/** sender 控制台的公共页面（菜单/字典按本控制台自持，前缀 /sender） */
export const senderManagementRoutes: RouteObject[] = [
  {
    path: 'menu_management',
    handle: { breadcrumb: '菜单管理', permission: PERMISSIONS.senderMenuList },
    element: withSuspense(<MenuManagementPage />),
  },
  {
    path: 'dict_management',
    handle: { breadcrumb: '字典管理', permission: PERMISSIONS.senderDictList },
    element: withSuspense(<DictManagementPage />),
  },
];

/** sender 控制台子树：IndexPage 之外的全部内部路由 */
export const senderRoutes: RouteObject[] = [
  { index: true, handle: { breadcrumb: '首页' }, element: withSuspense(<HomePage />) },
  {
    path: 'records',
    handle: { breadcrumb: '发送记录', permission: PERMISSIONS.senderRecordList },
    element: withSuspense(<RecordListPage />),
  },
  {
    path: 'templates',
    handle: { breadcrumb: '消息模板', permission: PERMISSIONS.senderTemplateList },
    element: withSuspense(<TemplateManagementPage />),
  },
  {
    path: 'channels',
    handle: { breadcrumb: '发送渠道', permission: PERMISSIONS.senderChannelList },
    element: withSuspense(<ChannelsPage />),
  },
  {
    // 路由段与菜单路径 /sender/dead-letters 对齐（ADR 0007：菜单路径精确匹配路由表）
    path: 'dead-letters',
    handle: { breadcrumb: '投递异常', permission: PERMISSIONS.senderDeadLetterList },
    element: withSuspense(<DeadLetterPage />),
  },
  ...senderManagementRoutes,
];
