import { CONSOLE_REGISTRY, type ConsoleKinds } from '@/shared/api/app-context';
import type { MyProfileApplication } from '@/shared/types';

export type ServiceCode = ConsoleKinds;

export interface ServiceEntry {
  code: ServiceCode;
  label: string;
  description: string;
  path: string;
  kind: 'internal' | 'external';
}

/** 工作台是跨服务的入口页，不属于任何业务控制台。 */
export const WORKSPACE_PATH = '/console-select';

export const SERVICE_REGISTRY: readonly ServiceEntry[] = [
  ...CONSOLE_REGISTRY.map((item) => ({
    code: item.code as ServiceCode,
    label: item.label,
    description: item.description,
    path: item.path,
    kind: 'internal' as const,
  })),
];

/**
 * 按当前用户的应用准入清单过滤可见服务入口。
 *
 * 服务端 GetMyProfile.applications 已是准入后的结果（非 admin 只含 t_r_user_application
 * 绑定且 enabled 的应用；admin 含全部启用应用）。此处仅做展示层过滤，唯一事实源是后端，
 * 不在此处硬编码任何「默认可见」的服务——否则会让未接入用户看到不该看的应用入口。
 *
 * @param applications profile 返回的准入应用；未加载完成时为 undefined，此时不展示任何入口。
 */
export function filterAdmittedServices(
  applications: readonly MyProfileApplication[] | undefined,
): readonly ServiceEntry[] {
  if (!applications) return [];
  const admittedCodes = new Set(
    applications
      .filter((app) => app.status === 'enabled')
      .map((app) => app.code),
  );
  return SERVICE_REGISTRY.filter((service) => admittedCodes.has(service.code));
}

export function isConsoleCode(code: ServiceCode): code is ConsoleKinds {
  return SERVICE_REGISTRY.some((service) => service.code === code);
}

/** admin-web 地址。 */
export function adminWebUrl(path = WORKSPACE_PATH): string {
  // 用当前页面的 origin，跟随 dev server 实际端口（4173 可能被 Windows 保留端口占用），
  // 不再硬编码 4173。
  return `${window.location.origin}${path}`;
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
