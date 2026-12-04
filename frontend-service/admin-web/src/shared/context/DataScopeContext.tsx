import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { profileApi } from '@/iam/api/iam';
import { setRequestDataScope } from '@/shared/api/request';
import type { MyProfileNamespace } from '@/shared/types';
import {
  DataScopeContext,
  type DataScopeContextValue,
} from '@/shared/context/data-scope-context';

/**
 * 数据范围上下文 Provider（ADR-0010）：当前"看哪个 namespace 的数据"。
 *
 * 选中的 namespace code 由请求层作为 X-Fa-Namespace-Code 头下发，服务端校验 ∈ 准入集合。
 * application 仅作为功能配置（角色归属/菜单）维度，不再决定数据隔离。
 * 切换范围后清空所有查询缓存，防止串数据。
 */
const DATA_SCOPE_STORAGE_KEY = 'data_scope_namespace_code';

function readStoredCode(): string {
  try {
    return localStorage.getItem(DATA_SCOPE_STORAGE_KEY) ?? '';
  } catch {
    return '';
  }
}

function writeStoredCode(code: string): void {
  try {
    localStorage.setItem(DATA_SCOPE_STORAGE_KEY, code);
  } catch {
    // ignore
  }
}

export function DataScopeProvider({
  children,
  preferredNamespaceCode,
}: {
  children: ReactNode;
  /** 进入某控制台时的默认数据范围；若该 namespace 在准入集合内则优先选中。 */
  preferredNamespaceCode?: string;
}) {
  const queryClient = useQueryClient();
  const initialSelection = preferredNamespaceCode || readStoredCode();
  const [namespaces, setNamespaces] = useState<MyProfileNamespace[]>([]);
  const [namespaceCode, setNamespaceCodeState] = useState<string>(initialSelection);
  const [isAdmin, setIsAdmin] = useState(false);
  const [loading, setLoading] = useState(true);
  // 只在挂载时读取一次初始选中值；切换范围不重新拉取准入集合（集合由权限分配决定）。
  const initialNamespaceCode = useRef(initialSelection);

  useEffect(() => {
    let cancelled = false;
    profileApi.get()
      .then((profile) => {
        if (cancelled) return;
        const spaces = profile.namespaces ?? [];
        setNamespaces(spaces);
        setLoading(false);
        // 超管（ADR-0009/0010）：旁路数据范围——清空范围选择态与请求层范围头，
        // 左上角不展示切换器。后端在 isAdmin 旁路之前仍解析范围头，
        // admin 若带陈旧 namespaceCode 会被准入校验拒绝，故必须从源头不发。
        if (profile.isAdmin) {
          setIsAdmin(true);
          setNamespaceCodeState('');
          writeStoredCode('');
          setRequestDataScope('');
          return;
        }
        // 选中态校验：已存 code 不在准入集合（换账号/权限变更）则回落到第一个。
        const valid = spaces.find(
          (space) => space.code === initialNamespaceCode.current && space.status === 'enabled',
        );
        if (valid) {
          setNamespaceCodeState(valid.code);
          writeStoredCode(valid.code);
        } else {
          const fallback = spaces.find((space) => space.status === 'enabled');
          const next = fallback?.code ?? '';
          setNamespaceCodeState(next);
          writeStoredCode(next);
        }
      })
      .catch(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []); // 仅在挂载时拉取一次；切换 namespace 不改变准入集合

  // 选中态与请求层模块状态保持同步；请求层读模块值优先、localStorage 兜底，
  // 这样首屏第一次请求（Provider 挂载即触发）也能带上已持久化的范围。
  useEffect(() => {
    setRequestDataScope(namespaceCode);
  }, [namespaceCode]);

  const setNamespaceCode = useCallback((code: string) => {
    // 只允许切到准入集合内启用的 namespace，防止构造非法 code 绕过前端选择。
    const allowed = namespaces.some((space) => space.code === code && space.status === 'enabled');
    if (!allowed) return;
    setNamespaceCodeState(code);
    writeStoredCode(code);
    // 清缓存：切换数据范围后所有列表必须重新按新 namespaceCode 拉取，防止串数据。
    queryClient.clear();
  }, [namespaces, queryClient]);

  const currentNamespace = useMemo(
    () => namespaces.find((space) => space.code === namespaceCode),
    [namespaces, namespaceCode],
  );

  const value = useMemo<DataScopeContextValue>(
    () => ({ namespaceCode, currentNamespace, namespaces, isAdmin, loading, setNamespaceCode }),
    [namespaceCode, currentNamespace, namespaces, isAdmin, loading, setNamespaceCode],
  );

  return <DataScopeContext.Provider value={value}>{children}</DataScopeContext.Provider>;
}
