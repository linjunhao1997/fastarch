/**
 * cd 控制台路由子树（path=/cd）。
 * 路径与 cd-service 迁移里的菜单种子精确匹配（/cd/containers、/cd/images、
 * /cd/clusters、/cd/workloads、/cd/menu_management、/cd/dict_management）；
 * 叶子路由必须声明 handle.permission：既用于直访守卫，也让 collectRouteMeta 登记
 * path → meta，否则服务端菜单项会因「路由表无对应页面」被跳过。
 */
import { lazy } from 'react';
import type { RouteObject } from 'react-router-dom';
import { withSuspense } from '@/shared/components/withSuspense';
import { PERMISSIONS } from '@/shared/types/permissions';

const ContainersPage = lazy(() => import('@/cd/pages/ContainersPage'));
const ImagesPage = lazy(() => import('@/cd/pages/ImagesPage'));
const ClustersPage = lazy(() => import('@/cd/pages/ClustersPage'));
const WorkloadsPage = lazy(() => import('@/cd/pages/WorkloadsPage'));
const PipelinesPage = lazy(() => import('@/cd/pages/PipelinesPage'));
const ReleasesPage = lazy(() => import('@/cd/pages/ReleasesPage'));
const MenuManagementPage = lazy(() => import('@/shared/pages/MenuManagementPage'));
const DictManagementPage = lazy(() => import('@/shared/pages/DictManagementPage'));

export const cdRoutes: RouteObject[] = [
  { index: true, element: withSuspense(<ContainersPage />) },
  {
    path: 'pipelines',
    handle: { breadcrumb: '发布流水线', permission: PERMISSIONS.cdReleaseList },
    element: withSuspense(<PipelinesPage />),
  },
  {
    path: 'releases',
    handle: { breadcrumb: '发布记录', permission: PERMISSIONS.cdReleaseList },
    element: withSuspense(<ReleasesPage />),
  },
  {
    path: 'containers',
    handle: { breadcrumb: '容器', permission: PERMISSIONS.cdContainerList },
    element: withSuspense(<ContainersPage />),
  },
  {
    path: 'images',
    handle: { breadcrumb: '镜像', permission: PERMISSIONS.cdImageList },
    element: withSuspense(<ImagesPage />),
  },
  {
    path: 'clusters',
    handle: { breadcrumb: '集群', permission: PERMISSIONS.cdClusterList },
    element: withSuspense(<ClustersPage />),
  },
  {
    path: 'workloads',
    handle: { breadcrumb: '工作负载', permission: PERMISSIONS.cdWorkloadList },
    element: withSuspense(<WorkloadsPage />),
  },
  {
    path: 'menu_management',
    handle: { breadcrumb: '菜单管理', permission: PERMISSIONS.cdMenuList },
    element: withSuspense(<MenuManagementPage />),
  },
  {
    path: 'dict_management',
    handle: { breadcrumb: '字典管理', permission: PERMISSIONS.cdDictList },
    element: withSuspense(<DictManagementPage />),
  },
];
