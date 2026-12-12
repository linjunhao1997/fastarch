import { createContext, useContext } from 'react';
import type { MyProfileApplication, MyProfileNamespace } from '@/shared/types';

/**
 * 数据范围上下文（ADR-0010）：当前"看哪个数据命名空间的数据"。
 *
 * 四个正交概念：
 *  - 控制台（ConsoleContext）：决定菜单/字典与 API 前缀，登录进入时锁定；
 *  - 数据范围（本上下文）：决定列表/详情过滤哪个 namespace 的数据，可左上角切换，
 *    由请求层作为 X-Fa-Namespace-Code 头下发；
 *  - 功能配置（application）：决定角色归属/菜单准入，X-Fa-App-Code 仅用于功能判权，
 *    与数据隔离无关；
 *  - 权限码：决定能做什么操作。
 */
export interface DataScopeContextValue {
  /** 当前选中的数据命名空间 code（admin 恒为空，不参与数据隔离） */
  namespaceCode: string;
  /** 当前选中的数据命名空间摘要 */
  currentNamespace: MyProfileNamespace | undefined;
  /** 用户可切换的数据命名空间清单（来自 GetMyProfile.namespaces） */
  namespaces: MyProfileNamespace[];
  /**
   * 是否平台超管：admin 旁路数据范围，左上角不展示切换器、
   * 请求不发 X-Fa-Namespace-Code（ADR-0009/0010）。
   */
  isAdmin: boolean;
  loading: boolean;
  setNamespaceCode: (code: string) => void;
  /**
   * IAM 管理域数据范围（ADR-0008/0010 双轨）：账号/角色/权限码/凭证按
   * X-Fa-App-Code → dataAppId 隔离。仅在 IAM 控制台提供「管理范围」下拉，
   * 无默认落地应用（未选择时后端 fail-closed）；超管恒为空且不下发（ADR-0009）。
   */
  applications: MyProfileApplication[];
  appCode: string;
  currentApplication: MyProfileApplication | undefined;
  setAppCode: (code: string) => void;
}

export const DataScopeContext = createContext<DataScopeContextValue | undefined>(undefined);

export function useDataScope(): DataScopeContextValue {
  const context = useContext(DataScopeContext);
  if (!context) throw new Error('useDataScope must be used within DataScopeProvider');
  return context;
}
