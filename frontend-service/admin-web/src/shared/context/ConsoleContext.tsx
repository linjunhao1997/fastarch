import { useMemo, type ReactNode } from 'react';
import { CONSOLE_LABELS, getConsole } from '@/shared/api/app-context';
import { ConsoleContext, type ConsoleContextValue } from '@/shared/context/console-context';

/**
 * 控制台上下文 Provider（ADR 0007）：登录即锁定，无运行时切换。
 *
 * 菜单/字典 API 前缀由 shared/api/app-context 的模块级值决定，
 * 这里只把当前控制台标识与展示名提供给页面。
 */
export function ConsoleProvider({ children }: { children: ReactNode }) {
  const consoleKind = getConsole();
  const value = useMemo<ConsoleContextValue>(
    () => ({ console: consoleKind, label: CONSOLE_LABELS[consoleKind] }),
    [consoleKind],
  );
  return <ConsoleContext.Provider value={value}>{children}</ConsoleContext.Provider>;
}
