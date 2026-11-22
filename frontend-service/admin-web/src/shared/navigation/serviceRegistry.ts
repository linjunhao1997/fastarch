import { CONSOLE_REGISTRY, type ConsoleKinds } from '@/shared/api/app-context';

export type ServiceCode = ConsoleKinds | 'cicd';

export interface ServiceEntry {
  code: ServiceCode;
  label: string;
  description: string;
  path: string;
  /** external 服务是独立部署，需要新标签页打开 */
  kind: 'internal' | 'external';
}

/** 工作台是跨服务的入口页，不属于任何业务控制台。 */
export const WORKSPACE_PATH = '/console-select';

export const CICD_PORT = 8084;

export const SERVICE_REGISTRY: readonly ServiceEntry[] = [
  ...CONSOLE_REGISTRY.map((item) => ({
    code: item.code as ServiceCode,
    label: item.label,
    description: item.description,
    path: item.path,
    kind: 'internal' as const,
  })),
  {
    code: 'cicd',
    label: 'CICD 平台',
    description: '构建、发布前检查、生产审批与回滚',
    path: '',
    kind: 'external',
  },
];

export function isConsoleCode(code: ServiceCode): code is ConsoleKinds {
  return code !== 'cicd';
}

/** 同主机 CICD 地址；?sso=1 只在服务端做一次 Cookie 会话交换。 */
export function cicdUrl(withSso = true): string {
  const host = window.location.hostname || '127.0.0.1';
  return `${window.location.protocol}//${host}:${CICD_PORT}/${withSso ? '?sso=1' : ''}`;
}

/** admin-web 地址，供 CICD 反向跳回工作台。 */
export function adminWebUrl(path = WORKSPACE_PATH): string {
  const host = window.location.hostname || '127.0.0.1';
  return `${window.location.protocol}//${host}:4173${path}`;
}

export function openCicdConsole(): void {
  recordServiceVisit('cicd');
  window.open(cicdUrl(true), '_blank', 'noopener,noreferrer');
}

const RECENT_KEY = 'fastarch_recent_services';
const MAX_RECENT = 4;

export interface RecentService {
  code: ServiceCode;
  visitedAt: number;
}

export function recordServiceVisit(code: ServiceCode): void {
  try {
    const current = getRecentServices().filter((item) => item.code !== code);
    const next = [{ code, visitedAt: Date.now() }, ...current].slice(0, MAX_RECENT);
    localStorage.setItem(RECENT_KEY, JSON.stringify(next));
  } catch {
    // 工作台最近访问是增强信息，localStorage 不可用时不阻断主流程。
  }
}

export function getRecentServices(): RecentService[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]') as unknown;
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter((item): item is RecentService => {
        if (!item || typeof item !== 'object') return false;
        const record = item as Record<string, unknown>;
        return (
          typeof record.code === 'string'
          && SERVICE_REGISTRY.some((service) => service.code === record.code)
          && typeof record.visitedAt === 'number'
        );
      })
      .slice(0, MAX_RECENT);
  } catch {
    return [];
  }
}
