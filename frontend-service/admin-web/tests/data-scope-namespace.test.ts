/**
 * ADR-0010 数据范围回归：
 * 数据隔离维度由 application 改为 namespace，请求头与存储键同步迁移；
 * X-Fa-App-Code 仅保留给功能判权（如 home/flow），不再承载数据范围。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { clearRequestDataScope, request, setRequestDataScope } from '@/shared/api/request';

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
    vi.stubGlobal('fetch', fetchMock);
    fetchMock.mockClear();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
    clearRequestDataScope();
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
});
