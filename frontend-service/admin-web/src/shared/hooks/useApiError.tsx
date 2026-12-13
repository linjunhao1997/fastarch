import { App } from 'antd';
import { useCallback } from 'react';
import { ApiError } from '@/shared/api/request';
import { FORBIDDEN_MESSAGE } from '@/shared/types/copywriting';

function resolveErrorMessage(error: unknown, defaultMessage: string): string {
  if (error instanceof Error) {
    if (error instanceof ApiError && (error.status === 403 || /permission denied/i.test(error.message))) {
      return FORBIDDEN_MESSAGE;
    }
    return error.message || defaultMessage;
  }
  if (typeof error === 'string') return error;
  if (error && typeof error === 'object' && 'message' in error) {
    const message = (error as { message?: unknown }).message;
    if (typeof message === 'string' && message) return message;
  }
  return defaultMessage;
}

export function useApiErrorNotification() {
  const { message } = App.useApp();

  return useCallback((error: unknown, defaultMessage: string) => {
    if (error instanceof Error && error.name === 'UnauthorizedError') return;
    const text = resolveErrorMessage(error, defaultMessage);
    // 带 trace 的失败提示：把 W3C trace-id 一起给出来，用户报障时直接给号，
    // 运维用这个号在网关/服务端日志里定位同一次请求。
    const traceId = error instanceof ApiError ? error.traceId : '';
    message.error(traceId ? `${text}（trace ${traceId}）` : text, traceId ? 8 : 3);
  }, [message]);
}
