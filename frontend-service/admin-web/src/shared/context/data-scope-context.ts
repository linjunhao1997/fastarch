import { createContext, useContext } from 'react';
import type { MyProfileApplication } from '@/shared/types';

/**
 * 数据范围上下文：当前"看哪家应用的数据"。
 *
 * 三个正交概念：
 *  - 控制台（ConsoleContext）：决定菜单/字典与 API 前缀，登录进入时锁定；
 *  - 数据范围（本上下文）：决定列表/详情过滤哪个应用的数据，可左上角切换；
 *  - 权限码：决定能做什么操作。
 */
export interface DataScopeContextValue {
  /** 当前选中的数据归属应用 code（admin 恒为空，不参与数据隔离） */
  appCode: string;
  /** 当前选中的应用摘要 */
  current: MyProfileApplication | undefined;
  /** 用户可切换的应用清单（来自 GetMyProfile.applications） */
  applications: MyProfileApplication[];
  /** 是否平台超管：admin 旁路数据范围，左上角不展示切换器、请求不发 X-Fa-App-Code（ADR-0009） */
  isAdmin: boolean;
  loading: boolean;
  setAppCode: (code: string) => void;
}

export const DataScopeContext = createContext<DataScopeContextValue | undefined>(undefined);

export function useDataScope(): DataScopeContextValue {
  const context = useContext(DataScopeContext);
  if (!context) throw new Error('useDataScope must be used within DataScopeProvider');
  return context;
}
