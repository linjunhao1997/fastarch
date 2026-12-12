/**
 * ADR-0010 数据范围回归（双轨）：
 * - 业务域：数据隔离维度由 application 改为 namespace（X-Fa-Namespace-Code）；
 * - IAM 管理域：账号/角色/权限码/凭证仍按 X-Fa-App-Code → dataAppId 隔离，
 *   由「管理范围」下拉显式选择（ADR-0008），未选择不注入（后端 fail-closed）；
 * - home/flow 的功能判权头由调用方显式传入，优先于注入值。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  clearRequestAppScope,
  clearRequestDataScope,
  request,
  setRequestAppScope,
  setRequestDataScope,
} from '@/shared/api/request';

function okJson(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('数据范围请求头（ADR-0010 namespace）', () => {
  const fetchMock = vi.fn(async () => okJson({}));

  beforeEach(() => {
    localStorage.clear();
    clearRequestDataScope();
    clearRequestAppScope();
    vi.stubGlobal('fetch', fetchMock);
    fetchMock.mockClear();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
    clearRequestDataScope();
    clearRequestAppScope();
  });

  function headersOf(callIndex = 0): Record<string, string> {
    return (fetchMock.mock.calls[callIndex][1] as RequestInit).headers as Record<string, string>;
  }

  it('普通请求用 X-Fa-Namespace-Code 下发数据范围，不再使用 X-Fa-App-Code', async () => {
    setRequestDataScope('org_a');
    await request('/iam/roles');
    const headers = headersOf();
    expect(headers['X-Fa-Namespace-Code']).toBe('org_a');
    expect(headers['X-Fa-App-Code']).toBeUndefined();
  });

  it('localStorage 的 data_scope_namespace_code 作为首屏兜底', async () => {
    localStorage.setItem('data_scope_namespace_code', 'project_b');
    await request('/iam/roles');
    expect(headersOf()['X-Fa-Namespace-Code']).toBe('project_b');
  });

  it('skipDataScope 自描述接口不带数据范围头', async () => {
    setRequestDataScope('org_a');
    await request('/authentication/my-profile', { skipDataScope: true });
    expect(headersOf()['X-Fa-Namespace-Code']).toBeUndefined();
  });

  it('clearRequestDataScope 清除 namespace 存储键与模块状态', async () => {
    localStorage.setItem('data_scope_namespace_code', 'org_a');
    setRequestDataScope('org_a');
    clearRequestDataScope();
    expect(localStorage.getItem('data_scope_namespace_code')).toBeNull();
    await request('/iam/roles');
    expect(headersOf()['X-Fa-Namespace-Code']).toBeUndefined();
  });

  it('选择管理范围后以 X-Fa-App-Code 下发（IAM 管理域，ADR-0008）', async () => {
    setRequestAppScope('sender');
    await request('/account/list');
    expect(headersOf()['X-Fa-App-Code']).toBe('sender');
  });

  it('未选择管理范围时不注入 X-Fa-App-Code（后端 fail-closed）', async () => {
    await request('/account/list');
    expect(headersOf()['X-Fa-App-Code']).toBeUndefined();
  });

  it('skipDataScope 自描述接口不带管理范围头', async () => {
    setRequestAppScope('sender');
    await request('/authentication/my-profile', { skipDataScope: true });
    expect(headersOf()['X-Fa-App-Code']).toBeUndefined();
  });

  it('调用方显式传入的 X-Fa-App-Code（功能判权头）优先于注入的管理范围', async () => {
    setRequestAppScope('sender');
    await request('/home/homepage', { headers: { 'X-Fa-App-Code': 'home' } });
    expect(headersOf()['X-Fa-App-Code']).toBe('home');
  });

  it('clearRequestAppScope 清除 app 存储键与模块状态', async () => {
    localStorage.setItem('data_scope_app_code', 'sender');
    setRequestAppScope('sender');
    clearRequestAppScope();
    expect(localStorage.getItem('data_scope_app_code')).toBeNull();
    await request('/account/list');
    expect(headersOf()['X-Fa-App-Code']).toBeUndefined();
  });
});
