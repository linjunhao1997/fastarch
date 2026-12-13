/**
 * sender 业务类型（对齐 sender.v1 proto，grpc-gateway JSON camelCase）。
 * 发送记录 = 落库实体；消息模板 = 应用内可复用内容定义。
 */
import type { ApplicationSummary } from '@/shared/types';

/** 单渠道投递结果：一次发送（同 dedupe_key）广播到多个渠道时，每个渠道各有一条记录 */
export interface ChannelDelivery {
  /** 该渠道对应的发送记录 id（重发/删除按它操作） */
  recordId: string;
  channel: string;
  /** pending / retrying / sent / failed */
  sendStatus: string;
  retryCount?: number;
  lastError?: string;
  updateTime: string;
}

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
  /** 列表聚合视图：同一 dedupe_key 下各渠道的投递明细（单渠道时只有一项） */
  channelResults?: ChannelDelivery[];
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
  channel?: string;
}

export interface ListMessagesResponse {
  page: import('@/shared/api/request').Page;
  records: MessageRecord[];
}

/**
 * 投递异常（死信）：投递层「主动放弃」一条消息时的留痕。
 * 跟发送记录的区别是——发送记录回答「发到哪一步」，异常回答「没人再管了」。
 */
export interface DeadLetter {
  id: string;
  /** 关联发送记录；消息体非法或记录已删时为空 */
  recordId?: string;
  /** retry_exhausted / record_missing / payload_invalid / channel_unavailable */
  reason: string;
  /** 放弃原因（最近一次投递错误） */
  error?: string;
  /** 原始队列消息体（仅消息体非法时有价值） */
  payload?: string;
  /** new / requeued / discarded（字典 dead_status） */
  status: string;
  retryCount?: number;
  channel?: string;
  recipient?: string;
  templateCode?: string;
  createTime: string;
  updateTime: string;
}

export interface ListDeadLettersParams {
  currentPage?: number;
  pageSize?: number;
  keyword?: string;
  status?: string;
  reason?: string;
}

export interface ListDeadLettersResponse {
  page: import('@/shared/api/request').Page;
  deadLetters: DeadLetter[];
}

/** 单个队列的运行时快照（broker passive 查询，不消费消息） */
export interface QueueStat {
  name: string;
  messages: number;
  consumers: number;
}

/**
 * 投递健康快照：队列深度/消费者、记录状态计数、异常待处理量。
 * queueAvailable=false 表示连队列都读不到，此时 queueError 给出原因。
 */
export interface DeliveryHealth {
  queueAvailable: boolean;
  queueError?: string;
  queues: QueueStat[];
  pending: number;
  retrying: number;
  failed: number;
  deadNew: number;
  oldestPendingSeconds: number;
  checkedAt: string;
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
