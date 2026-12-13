/**
 * sender 业务类型（对齐 sender.v1 proto，grpc-gateway JSON camelCase）。
 * 发送记录 = 落库实体；消息模板 = 应用内可复用内容定义。
 */
import type { ApplicationSummary } from '@/shared/types';

/** 发送记录（MessageRecord） */
export interface MessageRecord {
  id: string;
  recipient: string;
  templateCode: string;
  content: string;
  channel: string;
  /** pending / retrying / sent / failed（字典 send_status） */
  sendStatus: string;
  /** 投递失败原因（sendStatus=failed/retrying 时有值） */
  failReason?: string;
  /** 已自动重试次数（后台按延迟队列重试） */
  retryCount?: number;
  /** 最近一次失败原因（成功后也保留） */
  lastError?: string;
  /** 归属应用摘要（服务端配置回填，sender 应用） */
  application?: ApplicationSummary;
  version: string;
  createdBy: string;
  updatedBy: string;
  createTime: string;
  updateTime: string;
}

export interface SendMessageRequest {
  recipient: string;
  templateCode?: string;
  /** 服务端渲染前的原始内容；给了 templateCode 可留空 */
  content?: string;
  channel?: string;
  /** 模板变量：支持 {name} 与 {{name}} */
  variables?: Record<string, string>;
}

/** 发送渠道（MessageChannel） */
export interface MessageChannel {
  id: string;
  code: string;
  name: string;
  /** webhook / email / sms / im / test */
  type: string;
  webhookUrl: string;
  /** 只读：密钥是否已配置，明文不回传 */
  secretConfigured: boolean;
  enabled: boolean;
  remark: string;
  version: string;
  createdBy: string;
  updatedBy: string;
  createTime: string;
  updateTime: string;
  application?: ApplicationSummary;
}

export interface CreateChannelRequest {
  code: string;
  name: string;
  type: string;
  webhookUrl?: string;
  secret?: string;
  enabled: boolean;
  remark?: string;
}

export interface UpdateChannelRequest {
  id: string;
  code?: string;
  name?: string;
  type?: string;
  webhookUrl?: string;
  /** 留空表示保留原密钥 */
  secret?: string;
  enabled: boolean;
  remark?: string;
  version: string;
}

export interface ListChannelsParams {
  currentPage?: number;
  pageSize?: number;
  keyword?: string;
  type?: string;
}

export interface ListChannelsResponse {
  page: import('@/shared/api/request').Page;
  channels: MessageChannel[];
}

export interface ListMessagesParams {
  currentPage?: number;
  pageSize?: number;
  keyword?: string;
  sendStatus?: string;
}

export interface ListMessagesResponse {
  page: import('@/shared/api/request').Page;
  records: MessageRecord[];
}

/** 消息模板（MessageTemplate） */
export interface MessageTemplate {
  id: string;
  code: string;
  name: string;
  content: string;
  remark: string;
  /** 可用渠道 code，顺序即优先级；空表示未绑定（历史模板） */
  channels?: string[];
  /** 归属应用摘要（服务端配置回填，sender 应用） */
  application?: ApplicationSummary;
  version: string;
  createdBy: string;
  updatedBy: string;
  createTime: string;
  updateTime: string;
}

export interface CreateTemplateRequest {
  code: string;
  name: string;
  content: string;
  remark?: string;
  /** 多选渠道 code，顺序即优先级 */
  channels?: string[];
}

export interface UpdateTemplateRequest {
  id: string;
  code?: string;
  name?: string;
  content?: string;
  remark?: string;
  /** 传了即整体覆盖；不传则保留原绑定 */
  channels?: string[];
  version: string;
}

export interface ListTemplatesParams {
  currentPage?: number;
  pageSize?: number;
  keyword?: string;
}

export interface ListTemplatesResponse {
  page: import('@/shared/api/request').Page;
  templates: MessageTemplate[];
}
