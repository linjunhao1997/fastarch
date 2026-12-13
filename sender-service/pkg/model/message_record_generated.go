// Do not Edit Generated File.

package model

const (
	MessageRecordColumnId            = "id"
	MessageRecordColumnApplicationId = "application_id"
	MessageRecordColumnNamespaceId   = "namespace_id"
	MessageRecordColumnVersion       = "version"
	MessageRecordColumnIsDeleted     = "is_deleted"
	MessageRecordColumnCreateTime    = "create_time"
	MessageRecordColumnUpdateTime    = "update_time"
	MessageRecordColumnCreatedBy     = "created_by"
	MessageRecordColumnUpdatedBy     = "updated_by"
)

const (
	MessageRecordColumnRecipient    = "recipient"
	MessageRecordColumnTemplateCode = "template_code"
	MessageRecordColumnContent      = "content"
	MessageRecordColumnChannel      = "channel"
	MessageRecordColumnSendStatus   = "send_status"
	MessageRecordColumnFailReason   = "fail_reason"
	MessageRecordColumnDedupeKey    = "dedupe_key"
	MessageRecordColumnRetryCount   = "retry_count"
	MessageRecordColumnNextRetryAt  = "next_retry_at"
	MessageRecordColumnLastError    = "last_error"
)

// 发送状态取值（字典 send_status 的代码值）。
// retrying 表示「失败过、已排进延迟重试队列」，failed 是重试耗尽后的终态。
const (
	SendStatusPending  = "pending"
	SendStatusRetrying = "retrying"
	SendStatusSent     = "sent"
	SendStatusFailed   = "failed"
)
