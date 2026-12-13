/**
 * sender 业务 API（sender.v1，路径 /sender/...）。
 * 从共享 request 层发出，自动带 JWT；菜单/字典走 shared/api/menu-dict-api 动态前缀。
 */
import { request } from '@/shared/api/request';
import type {
  CreateChannelRequest,
  CreateTemplateRequest,
  DeadLetter,
  DeliveryHealth,
  ListChannelsParams,
  ListChannelsResponse,
  ListDeadLettersParams,
  ListDeadLettersResponse,
  ListMessagesParams,
  ListMessagesResponse,
  ListTemplatesParams,
  ListTemplatesResponse,
  MessageChannel,
  MessageRecord,
  MessageTemplate,
  SendMessageRequest,
  UpdateChannelRequest,
  UpdateTemplateRequest,
} from '@/sender/types/sender';

const buildListUrl = (
  base: string,
  currentPage = 1,
  pageSize = 10,
  keyword = '',
  extra?: Record<string, string>,
) => {
  const params = new URLSearchParams({
    current_page: String(currentPage),
    page_size: String(pageSize),
  });
  const trimmed = keyword.trim();
  if (trimmed) params.set('keyword', trimmed);
  for (const [key, value] of Object.entries(extra ?? {})) {
    if (value) params.set(key, value);
  }
  return `${base}?${params.toString()}`;
};

export const messageApi = {
  /** 发送消息：给 templateCode + variables 时由服务端渲染模板；channel 填发送渠道 code 即真实投递 */
  send: (data: SendMessageRequest) =>
    request<MessageRecord>('/sender/messages', { method: 'POST', body: data }),
  get: (id: string) => request<MessageRecord>(`/sender/records/${id}`),
  list: ({ currentPage = 1, pageSize = 10, keyword = '', sendStatus, channel }: ListMessagesParams = {}) =>
    request<ListMessagesResponse>(
      buildListUrl('/sender/records', currentPage, pageSize, keyword, {
        send_status: sendStatus ?? '',
        channel: channel ?? '',
      }),
    ),
  delete: (id: string) => request<void>(`/sender/records/${id}`, { method: 'DELETE' }),
  /** 手动重发：复用原记录、重置重试计数后重新排队（只对 failed 记录有效） */
  resend: (id: string) => request<MessageRecord>(`/sender/records/${id}/resend`, { method: 'POST' }),
};

export const templateApi = {
  create: (data: CreateTemplateRequest) =>
    request<MessageTemplate>('/sender/templates', { method: 'POST', body: data }),
  get: (id: string) => request<MessageTemplate>(`/sender/templates/${id}`),
  list: ({ currentPage = 1, pageSize = 10, keyword = '' }: ListTemplatesParams = {}) =>
    request<ListTemplatesResponse>(buildListUrl('/sender/templates', currentPage, pageSize, keyword)),
  update: (id: string, data: UpdateTemplateRequest) =>
    request<void>(`/sender/templates/${id}`, { method: 'PATCH', body: data }),
  delete: (id: string) => request<void>(`/sender/templates/${id}`, { method: 'DELETE' }),
};

export const channelApi = {
  create: (data: CreateChannelRequest) =>
    request<MessageChannel>('/sender/channels', { method: 'POST', body: data }),
  get: (id: string) => request<MessageChannel>(`/sender/channels/${id}`),
  list: ({ currentPage = 1, pageSize = 10, keyword = '', type = '' }: ListChannelsParams = {}) =>
    request<ListChannelsResponse>(
      buildListUrl('/sender/channels', currentPage, pageSize, keyword, { type }),
    ),
  update: (id: string, data: UpdateChannelRequest) =>
    request<void>(`/sender/channels/${id}`, { method: 'PATCH', body: data }),
  delete: (id: string) => request<void>(`/sender/channels/${id}`, { method: 'DELETE' }),
};

/** 投递异常（死信）：异步投递里唯一能兜住「消息没人再管」的地方 */
export const deadLetterApi = {
  list: ({ currentPage = 1, pageSize = 10, keyword = '', status = '', reason = '' }: ListDeadLettersParams = {}) =>
    request<ListDeadLettersResponse>(
      buildListUrl('/sender/dead-letters', currentPage, pageSize, keyword, { status, reason }),
    ),
  /** 重投：把关联记录重置为待发送并重新排队（关联记录已删时只允许忽略） */
  requeue: (id: string) => request<DeadLetter>(`/sender/dead-letters/${id}/requeue`, { method: 'POST' }),
  /** 忽略：确认不再重投，只留痕 */
  discard: (id: string) => request<DeadLetter>(`/sender/dead-letters/${id}/discard`, { method: 'POST' }),
};

/** 投递健康快照：看板与巡检共用，只读 */
export const deliveryHealthApi = {
  get: () => request<DeliveryHealth>('/sender/delivery-health'),
};
