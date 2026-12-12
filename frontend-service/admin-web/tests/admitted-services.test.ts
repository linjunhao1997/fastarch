import { describe, expect, it } from 'vitest';
import { filterAdmittedServices } from '@/shared/navigation/serviceRegistry';
import type { MyProfileApplication } from '@/shared/types';

function app(code: string, status = 'enabled'): MyProfileApplication {
  return { id: code, code, name: code, status };
}

describe('应用入口按准入清单过滤（ADR-0010）', () => {
  it('只展示已接入且启用的应用，未接入的不出现', () => {
    const services = filterAdmittedServices([app('home'), app('sender')]);
    expect(services.map((s) => s.code)).toEqual(['sender', 'home']);
  });

  it('disabling 的应用不展示', () => {
    const services = filterAdmittedServices([app('flow', 'disabled'), app('iam')]);
    expect(services.map((s) => s.code)).toEqual(['iam']);
  });

  it('空清单或加载中（undefined）不展示任何入口', () => {
    expect(filterAdmittedServices([])).toEqual([]);
    expect(filterAdmittedServices(undefined)).toEqual([]);
  });

  it('admin 全量接入时展示所有控制台（8084 下线后 CICD 并入 /cd 内部控制台）', () => {
    const codes = ['iam', 'sender', 'flow', 'home', 'cd'];
    const services = filterAdmittedServices(codes.map((code) => app(code)));
    expect(services.map((s) => s.code)).toEqual(codes);
    expect(services.every((s) => s.kind === 'internal')).toBe(true);
  });

  it('旧 cicd 外部入口 code 被忽略，不渲染幽灵入口（独立 8084 控制台已下线）', () => {
    const services = filterAdmittedServices([app('cicd'), app('iam')]);
    expect(services.map((s) => s.code)).toEqual(['iam']);
  });

  it('未知 code 被忽略，不渲染幽灵入口', () => {
    const services = filterAdmittedServices([app('unknown-app'), app('iam')]);
    expect(services.map((s) => s.code)).toEqual(['iam']);
  });
});
